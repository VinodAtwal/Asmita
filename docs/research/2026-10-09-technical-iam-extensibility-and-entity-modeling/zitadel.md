## System: Zitadel

### Extensibility / plug-and-play

Zitadel is **event-sourced**: every mutation is a `Command` that produces an append-only event, and read
models are projections of those events. The `Command` interface is narrow — `Aggregate()`, `Type()`,
`Payload()`, `UniqueConstraints()`, `Fields()` — so adding a new aggregate or event type is a
compile-time operation, not a plugin registration (`internal/eventstore/event.go:22-41`). The write path
(`internal/eventstore/v3/push.go`) runs in **one transaction**: it inserts the event rows via the
`eventstore.push()` SQL function into `eventstore.events2`, applies every command's unique constraints
(`internal/eventstore/v3/unique_constraints.go`, all adds/deletes in a single exec), writes `fields`, and
then, in the same tx, enqueues webhook "execution" jobs (line 107-131). Consumers never need an
outbox; the events table itself is the durable log.

Read models come in two flavours. **Aggregates** (query/write models) are rebuilt by reducing an
aggregate's event stream on demand (`internal/eventstore/read_model.go`, e.g. password verification
rebuilds the hash, see below). **Projections** are asynchronous, position-cursor handlers
(`internal/eventstore/handler/v2/handler.go`): each projection declares its event reducers, is advanced
by a `pg_try_advisory_xact_lock` per projection+instance, restarts from `projections.current_states`
(stored position + in_tx_order), and executes all reduced statements for a batch in one tx. Their
tables are created idempotently (`CREATE TABLE IF NOT EXISTS`, `init.go:228-298`) and **backfilled
from the event history at install** because every handler is also a `migration.Migration`
(`handler.go`—`var _ migration.Migration`). This is the key extensibility seam: a new read model is a
new handler struct + event-type registration; nothing about the event store changes. Event payloads
are decoded into typed events via a registry (`eventstore.RegisterFilterEventMapper`, e.g.
`internal/repository/session/eventstore.go:6-23`).

**Business extension** currently spans two Action systems. Actions **v1** runs user-supplied
**JavaScript in-process** in a goja VM (`internal/actions/actions.go`, `config.go` instantiates
`goja.New()`), triggered at fixed points — post-authentication, pre/post-user-creation,
pre-userinfo/access-token/SAML-response — enumerated in `internal/domain/flow.go` (`TriggerType`,
`FlowType ExternalAuthentication/CustomiseToken/InternalAuthentication/CustomizeSAMLResponse`).
Call sites are hard-coded, e.g. `internal/api/oidc/userinfo.go:457`, login `custom_action.go:150,225,346,423`,
SAML `storage.go:393`. Actions **v2** replaces this with **external webhook executions**: an
`Execution` targets an endpoint/webhook (`internal/domain/execution.go` — `ExecutionType
Request/Response/Function/Event`), is matched via
`ExecutionRouter().GetEventBestMatch(...)`/`GetTriggerBestMatch` in the command layer
(`internal/execution/execution.go`, `internal/execution/router.go`), and is picked up by a river
queue worker (`internal/execution/worker.go`) that calls the target with a signed body. The queue job
is created inside the push transaction, so executions are at-least-once with the event. v1 Actions run
in addition when v2 executions exist for the same trigger (docs, actions_v2 concept page). The
projection a layer for both: `projections.actions3` (v1), `projections.executions1` +
`_executions1_targets` (v2).

**Integration providers are NOT plug-and-play**: they are compile-time Go. IDP federation is
dispatched by a switch on `domain.IDPType` in the write model
(`internal/command/idp_model.go:2229-2319`, `NewAllIDPWriteModel`), each type constructing a
provider from one of the vendor packages under `internal/idp/providers/{apple,azuread,github,gitlab,\
google,oauth,oidc,jwt,ldap,saml,zitadel}` behind the `Provider` interface (`internal/idp/provider.go`).
Adding an IDP type means a new enum value, an OAuth/OIDC "generic" template style provider package, a
write model, API handlers and projections (`idp_templates6`). Notification channels are the same:
`internal/notification/senders/email.go`/`sms.go` hard-compose a `Chain` of `channels.NotificationChannel`
(SMTP/webhook/fs/log/twilio…) from per-instance config, no runtime registry. Provider composition is
the seam; adding a channel is a code change. (Webhook is the out-of-the-box escape hatch in both
notifications and actions.)

**Password hashing follows the same compile-time pattern but is operator-configurable.**
`internal/crypto/passwap.go` wraps `github.com/zitadel/passwap`: `Hasher` embeds the lib's `*Swapper`
(hash + verifiers) and adds prefix-based demultiplexing (`Prefixes`, `HexSupported`) so legacy
encodings are identified and verified (`EncodingSupported`, `ValidateEncodedHash`). Verifiers are
imported for argon2i/argon2id, bcrypt, scrypt, pbkdf2, sha2, phpass, drupal7 and MD5 variants —
enabling "import existing users with hashed passwords" and algorithm migration. The hashing scheme is
**process-level config, not a tenant policy**: `cmd/defaults.yaml` sets only ONE active `Hasher`
(default `bcrypt`, cost 14) plus `Limits` bounding imported-hash cost parameters and a `Verifiers`
list (`cmd/defaults.yaml:875-928,930-944`, PHC-string format). On successful login the store records a
re-hash automatically if the stored hash doesn't match current parameters —
`User.NewHumanPasswordHashUpdatedEvent` is appended after `passwap`'s `VerifyAndUpdate`
(`internal/command/user_human_password.go:264`, `425-453`). Password *complexity* is tenant-scoped
policy (see data model).

### Entity / data model

**Event store.** All events land in `eventstore.events2`
(`cmd/setup/14/02_create_and_fill_events2.sql`, `internal/eventstore/v3/push.sql`): columns
`instance_id, owner, aggregate_type, aggregate_id, revision, creator, event_type, payload, sequence,
created_at, position, in_tx_order`; PK `(instance_id, aggregate_type, aggregate_id, sequence)`
(`cmd/setup/14/03_events2_pk.sql`). Uniqueness invariants live in `eventstore.unique_constraints`
(PK `(instance_id, unique_type, unique_field)`, optional `owners TEXT[]` for cascading deletes;
`cmd/initialise/sql/10_unique_constraints_table.sql`) and are applied transactionally on push rather
than by DB constraints on the aggregates. `eventstore.fields` (`cmd/setup/28.sql`) stores
aggregate-level numeric/text/bool fields with `value_must_be_unique` for efficiently finding an
aggregate by a field value.

**Projections.** Every read table is `projections.*` with a **versioned suffix**; the query layer only
talks to these. Examples: `projections.users14` (+ `_humans`, `_machines`, `_notify`)
(`internal/query/projection/user.go:11-14`), `projections.orgs1`, `projections.instances*`
(`projection.go:26,49,62,137,173`), `projections.password_complexity_policies2`,
`projections.user_auth_methods5`, `projections.idp_user_links3`, `projections.idp_templates6`,
`projections.actions3`, `projections.executions1`. `projections.login_names3` is a **SQL view**
over `login_names3_users`, `login_names3_domains`, `login_names3_policies` — login names are
derived (username × org domains, with a custom-vs-default policy LATERAL join, `login_name.go:74`,
`login_name_query.sql`). Cursor/backfill state is itself in projections tables (`current_states`,
`locks`, `failed_events2`, projection.go:19-21). A projection's DDL is emitted idempotently by the
handler's table/view checks, so schema versioning is per-projection, not a global migration chain.

**Users.** `UserType` is `Human|Machine` (`internal/domain/user.go:25-32`). Humans carry
profile/email/phone/password state in the `_humans` projection table; machines carry
`description, secret, access_token_type`. Username uniqueness is **instance-scoped via the
`usernames` unique-constraint type** (the unique field concatenates user + resource owner for
org-scoped usernames under `MustBeDomain`), see `internal/repository/user/user.go:14,29-37`. External
identity links are their own projection (`idp_user_links3`, keyed by instance + idp + external user)
with a `external_idps` unique constraint on `idpConfigID + externalUserID`
(`internal/repository/user/human_external_idp.go:11-35`).

**Credentials.** The password hash is stored **only in event payloads, never in a projection**: a
`HumanPasswordChangedEvent` carries `Secret *crypto.CryptoValue` (AES-encrypted) or an
`encoded_hash` for imported/hashed values (`internal/repository/user/user.go`). The users projection
reduces only *markers* (`password_set`, `password_changed`, `password_change_required`,
`user.go:37-38,122-123,955-975`). Verification therefore **rebuilds the hash from the event stream**
(`internal/query/user_password.go` `HumanPasswordReadModel`), then calls the passwap verifiers —
with lockout/tarpit logic and a `HumanPasswordCheckSucceeded/Failed` event append in the same push
(`command/user_human_password.go:425-453`). Multi-factor/auth factors are event types and a
`user_auth_methods5` projection reduction (TOTP/U2F/passwordless/password/OTPSMS/OTPEmail/IDP/
recovery code/private key). Authentication *sessions* are their own aggregate with per-step check
events (password/intent/webauthn/totp/otp checked, token set, terminate — `repository/session/*`).
Password complexity policy is per-org-with-instance-default (`projections.password_complexity_policies2`,
`is_default` column; `domain/policy_password_complexity.go:17-57`), enforced at command time
(`command/user_human_password.go:239,269-284`).

**Tenancy.** The **instance is the hard partition**: `instance_id` leads every events2 PK, every
projection PK, the unique-constraints PK, and `projections.current_states`. Access is instance-filtered
at query time (no Postgres RLS found) and projection workers take one advisory lock per projection and
*instance*. The **org is the secondary `resource_owner` scope** — the org aggregate's own
`ResourceOwner` is its ID — and the layer below instance for policies (custom policy wins over
instance default via `is_default`). Instance domains are globally unique
(`instance_domain` created with `IsGlobal: true`, `internal/repository/instance/domain.go:17-31`),
org names are instance-scoped (`org_name`, per-instance).

**Migrations.** Setup is numbered Go/SQL steps (01..80) registered in `cmd/setup/config.go`
(`Steps` struct ~line 127) plus `steps.yaml`; each step implements `migration.Migration` and its
progress is itself **event-sourced on the `system` aggregate** (`internal/migration/migration.go`,
`system.migration.*` events). Projection re-init/backfill is a *repeatable* "projection_tables"
step that runs every handler's `Init`+`Execute` (`cmd/setup/projections.go`). Zitadel is mid-way
through a documented transition to relational-as-system-of-record: `internal/AGENTS.md` states this,
and a `relational_tables` projection
(`internal/query/projection/relational_table.go`) already reduces events into a denormalised v3
domain (`backend/v3/domain/user.go`, `backend/v3/storage/database`) — inference that the classic
events+projections pair is being complemented, even partially superseded, by a relational layer.

### Source pins

- Commit: `8a54a2a0c611b244a282bab70060e6e9bc7cfce3` (2026-10-06, "docs: add AI chat assistant to docs (#12883)").
- Clone: `.refs/zitadel` (this repo), files cited above by path:line.
- Docs (web): actions v2 concept — `https://zitadel.com/docs/concepts/features/actions_v2`
  (Endpoint/Target/Execution; conditions Request/Response/Function/Event; v1 Actions still executable).

---

**Summary for Asmita.** Zitadel is architected as events-first: one tx writes `eventstore.events2` +
unique constraints + outbox "execution" jobs; read models are either on-demand aggregate
reductions or position-cursor projections whose tables are idempotently created and backfilled from
the events (their DDL lives in the handler, not a global migration chain). Extension seams are
compile-time Go (IDP providers, notification channels) plus two runtime business hooks: legacy v1
Actions (inline goja JS at fixed trigger points) being superseded by v2 Executions (signed webhooks
queued inside the write tx) — v2 is genuinely "plug-and-play" without code changes. Password hashing
is operator-level config over a passwap Swapper (prefix-demuxed verifiers for argon2/bcrypt/scrypt/
pbkdf2/sha2/legacy MD5), with auto-rehash-on-login recorded as an event and cost-limits for imports;
complexity, by contrast, is a per-org policy. Passwords live only in events (encrypted), read models
hold markers; MFA and sessions are event types with projections. Tenancy is instance_id-everywhere
(no RLS, advisory-lock parallelism + query-time filtering) with org as resource-owner scope. For
Asmita: the durable choices worth borrowing are the transaction-scoped side-effect enqueue, the
handler-as-migration backfill trick, per-tenant policy defaults, and the passwap-style multi-verifier
hash migration path; the notable contrarian finding is that provider "extensibility" in Zitadel is
NOT a plugin registry — it's Go structs and a webhook escape hatch.