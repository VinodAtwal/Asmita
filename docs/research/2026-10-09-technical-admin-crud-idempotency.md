# Admin CRUD APIs — HTTP shape, idempotency, audit seam, error model (M1.5)

> Synthesized 2026-10-09 from four axis notes in `docs/research/2026-10-09-technical-admin-crud-idempotency/`:
> `admin-crud-shape.md`, `idempotency-keys.md`, `contract-audit-seam.md`, `error-concurrency.md`.
> Feeds design `docs/designs/M1-identity-directory/012-admin-crud.md` (M1.5, issue per `MILESTONES.md`).
> Primary sources: `draft-ietf-httpapi-idempotency-key-header-07`, RFC 9457/9110/6585/6901/8941,
> Google AIPs, Azure REST Guidelines, Postgres 18 docs, pgx v5.9.2 source, Stripe/AWS docs, and the
> pinned upstream IAM clones (`docs/references/upstream-codebases.md`: keycloak@3c612ce, kratos@b86338d,
> zitadel@8a54a2a). Repo evidence cited as `path:line`.

**Scope of M1.5** (`MILESTONES.md:122`): "Admin CRUD APIs (users/groups/attributes) through the gateway
+ contract interface; idempotency; audit on every mutation (in-tx)". *Done when*: "CRUD round-trip;
replayed idempotency key returns same result; audit row per mutation". Deps 1.3 + 1.4 are complete;
the outbox-driven event shipping (`iam.v1.*`) is a separate M1.7 row (`MILESTONES.md:124`).

**One-paragraph recommendation.** Ship a versioned, resource-oriented admin surface (`/admin/v1`) with
`PATCH`-only partial updates, soft-delete via status transitions exposed as `:verb` `POST` actions, and
list responses in an object envelope from day one. Require an `Idempotency-Key` header on every
mutating `POST`/`PATCH`, scoped `(tenant_id, operation, key)` with the tenant taken only from the verified
session, and persist the key row + business write + `audit_log` row in the **same local transaction**
(no `directory.outbox` yet — that is M1.7). Add a narrow `audit/contract.AuditRecorder` seam
(`RecordAudit(ctx, pgx.Tx, Entry) error`) satisfied structurally by `*audit.Store` and injected by
`cmd/asmita`; `directory` imports only `audit/contract`. Return RFC 9457 `application/problem+json`
with a stable `code` extension and an `errors[]` array; defer ETag/If-Match optimistic concurrency.

---

## 1. HTTP surface shape

RFC 9110 makes `POST`/`PATCH` non-idempotent and `PUT`/`DELETE` idempotent
([draft, quoting RFC 9110](https://datatracker.ietf.org/doc/html/draft-ietf-httpapi-idempotency-key-header-07),
Primary) — every choice below is about how much theoretical idempotency the surface realizes and where a
key must cover `POST`/`PATCH`. The upstream IAM admin APIs disagree on nearly every axis, so no single
one transfers; the design must pick deliberately.

**Update verb.** Keycloak `PUT` is a partial merge (null ignored, `UserResource.java:195`), Kratos exposes
both `PUT` (full) and `PATCH` (RFC 6902 JSON Patch, `identity/handler.go:1067,1269`), Zitadel uses
`PATCH` partial with `PUT` reserved for whole-resource `Set` (`API_DESIGN.md:254`), and Azure's `PUT` is a
wholesale replace while Google "strongly discourages" `PUT` because adding a field later breaks wholesale
replacement ([AIP-134](https://google.aip.dev/134), Primary). Asmita's data model writes only column
subsets (`005` app-maintains `updated_at`; membership mutations flip `status` only), so **`PATCH` partial
update with no `PUT`** is the natural fit and avoids the "PUT wipes unknown fields" trap.

**Delete and lifecycle.** Keycloak/Kratos hard-delete; Zitadel returns no error when the target is absent
(`API_DESIGN.md:255`); Azure mandates `204` even if absent; Google returns `404` unless `allow_missing` and
has a full soft-delete model (`delete_time`/`purge_time`/`:undelete`) ([AIP-135](https://google.aip.dev/135),
[AIP-164](https://google.aip.dev/164), Primary). Asmita has **no hard-delete path**: `users.status ∈
{active,disabled,deleted}`, `groups.status ∈ {active,deleted}`, `memberships.status ∈ {active,revoked}`
(`009-directory-data-model.md:65,85,95`). So `DELETE` cannot be physical; the design chooses a soft-delete
transition returning `204`, plus explicit `:verb` actions. AIP-134 forbids writable state fields in
`Update` ("state fields must not be directly writable"), so transitions are `POST /{resource}/{id}:disable`
etc., not `PATCH {"status":…}` — which also gives each transition a clean reserved event/audit
(`008` §7.2 Q4).

**Listing.** Kratos returns a bare array (`oryx/pagination/header.go:43`); Google and Azure are adamant
that an object envelope with a page token/link exist from day one, since adding pagination to a bare array
is a breaking change ([AIP-158](https://google.aip.dev/158), Azure REST Guidelines, Primary). Adopt the
object envelope now (`items` + `next_page_token`/`nextLink`-style + `total_size`), even if M1 ships
`limit`/`offset`; uuidv7 keys make later keyset/cursor pagination cheap.

**State transitions.** Zitadel's `:deactivate`/`:lock`/`:reactivate` (`user_service.proto:616,678`) and
Google's `:verb` custom-method rule ([AIP-136](https://google.aip.dev/136)) both say lifecycle is not a
writable field. Asmita reserves per-transition event subjects (`008` §7.2 Q4), so `POST /{id}:disable`
etc. gives each transition a clean audit/event; a bare `PATCH {"status":...}` would make "which transition
fired" a payload-diff problem.

**Membership is Asmita's genuine divergence.** Keycloak models join/leave as an idempotent sub-resource
(`PUT`/`DELETE /users/{id}/groups/{groupId}`), Zitadel as batch add/remove on a group, Kratos has none.
Asmita's `009` models membership as a first-class entity with its own uuidv7 id and event subject
(`009-directory-data-model.md:91`, history-preserving revoke/re-join `:98-104`). No upstream REST shape
matches that; the design must choose nested write paths under the group
(`/groups/{group_id}/memberships`, `/…/{user_id}`) — which match Keycloak/Zitadel ergonomics while the
first-class id rides on the resource — or a flat `/memberships` collection matching the entity model.

**Attribute schemas.** No upstream analog: Kratos schemas are config-file, Keycloak user-profile is realm
config, so `009`/`010`'s append-only published-version model has no REST shape to copy (build it). This is
the fuzziest part of the M1.5 "attributes" scope and is carried to §7.

## 2. Idempotency keys

There is **no RFC** — only `draft-ietf-httpapi-idempotency-key-header-07`, expired 2026-04-18 and archived
([IETF Datatracker](https://datatracker.ietf.org/doc/draft-ietf-httpapi-idempotency-key-header), Primary);
MDN classifies the `Idempotency-Key` header as Experimental + Non-standard
([MDN](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Idempotency-Key), Established).
Adopt it as **guidance, not a normative spec**. The header is an RFC 8941 Item Structured Header whose
value MUST be a String; clients MUST NOT send more than one; a UUID is recommended.

The draft's error mapping is the part implementations converge on: missing key on a documented idempotent
operation → **400**; same key with a different payload/fingerprint → **422**; retry while the original is
still in flight → **409** (SHOULD-level; the draft explicitly softened an earlier MUST). Fingerprinting is
a MAY: a checksum/digest of the payload or selected fields. The draft does **not** require byte-identical
replay — it says to return "the result of the previously completed operation", and Google AIP-155
explicitly permits returning a stale-equivalent/current resource instead of the historical bytes
([AIP-155](https://google.aip.dev/155), Primary). Stripe is the stricter de-facto reference: it caches the
stored status + body (including most failures, even 500s, but not 400s that fail before execution), keys
are 24h TTL, and reuse with a different body yields an `idempotency_error`
([Stripe idempotent requests](https://docs.stripe.com/api/idempotent_requests), Primary).

**Scoping is the security-critical rule.** AWS scopes client tokens by region/zone — the same token in a
different region launches again ([AWS EC2](https://docs.aws.amazon.com/ec2/latest/devguide/ec2-api-idempotency.html),
Primary). The draft's own security section warns that a global namespace lets an attacker who guesses a
key read another tenant's cached response. Asmita's rule 4 ("tenant context only from the verified
session/token — never request input") fixes the scope tuple as `(tenant_id, operation, idempotency_key)`,
with `operation` named independently of the URL version (so `/v1/orders` and `/admin/v1/users` don't fork
namespaces) — matching OWASP multi-tenant guidance (tenant from trusted session, RLS `FORCE`).

**Implementation pattern (Postgres/Go).** A dedicated table keyed by the scoped tuple, holding a request
fingerprint, a state, and the recorded response. Race safety comes from Postgres atomicity: either
`INSERT ... ON CONFLICT` (documented atomic under concurrency,
[PostgreSQL 18 INSERT](https://www.postgresql.org/docs/current/sql-insert.html), Primary) or catching
SQLSTATE **23505** from the unique constraint and re-reading. Application-level check-then-act is
rejected. Store the key row in the **same local transaction** as the business write + audit row
([microservices.io transactional outbox](https://microservices.io/patterns/data/transactional-outbox.html),
Established); on commit the replay is durable, on rollback nothing persists. Add `FORCE ROW LEVEL SECURITY`
as defence in depth. Reject: a global key namespace (cross-tenant disclosure), byte-for-byte replay
mandates, in-process-only caches (don't survive multi-instance), and third-party idempotency libraries.

### Concurrent-duplicate handling (must be decided, not assumed)

Sources conflict on the concurrent-duplicate case: the IETF draft returns **409**; Stripe says a concurrent
duplicate is *not cached* and is freely retryable; some libraries single-flight-wait-and-replay. Asmita
must pick one and document it. The Postgres unique-constraint approach naturally yields "second writer
blocks on the index, then gets 23505" — i.e. 409 after the first commits, or a wait. This is a §8 question.

## 3. Contract + audit seam (module boundaries)

The boundary law is: a module may import another module **only** through its `contract/` package
(`docs/STRUCTURE.md:60,87`; enforced literally at `scripts/check-boundaries.sh:72-81`, which only inspects
`github.com/VinodAtwal/Asmita/` paths — third-party imports are invisible to it). `modules/directory`
therefore must reach audit via `modules/audit/contract`, never `modules/audit`.

D008 already names the seam: "`modules/audit/contract` gains `RecordAudit(ctx, tx, entry)`"
(`008-identity-directory.md:63-65,204`). Recommendation: put both the `Entry` DTO (already present,
`modules/audit/contract/entry.go`) and a **narrow** interface — `type AuditRecorder interface { RecordAudit(ctx context.Context, tx pgx.Tx, e Entry) error }` — in `audit/contract`. `*audit.Store` satisfies it
structurally; `cmd/asmita` injects the concrete store. This mirrors the repo's existing centralised-seam
pattern (`libs/spi.Publisher` in a lib, implemented by `modules/audit.InboxPublisher`,
`libs/spi/publisher.go:20-22`). The Go-idiomatic alternative (declare the interface in the consumer) is
noted but rejected for now: the DTO has to be shared anyway (audit's method already takes
`contract.Entry`), so a consumer-side DTO would add a second shape + adapter — speculative abstraction
(STRUCTURE rule 10). Revisit per-consumer at the second consumer (M2/M3).

**Transaction parameter = `pgx.Tx`.** It is the repo-wide tx type (`libs/tenancy/tenancy.go:34`), the type
`audit.Store.Record` already takes (`modules/audit/store.go:37`), adds no new module dependency (pgx is
inventory-approved, `STRUCTURE.md:118`, and already direct in both modules), and — the decisive property —
`*pgxpool.Pool` does **not** implement `pgx.Tx`, so the compiler structurally prevents "audit opens its
own connection". A minimal `Execer` interface is possible but must still return `pgconn.CommandTag`, so it
saves nothing on imports; keep it as a documented alternative for unit-level fakes only.

**One-transaction invariant.** STRUCTURE rule 3 (`docs/STRUCTURE.md:57-59`) and rule 7 (`:66-67`) and D006
(`006-outbox-audit-demo.md:86-88`) require business row + outbox + audit on one tx. At M1.5 there is no
outbox row (see below); the invariant becomes business row + idempotency row + `audit_log` row on one
`pgx.Tx`. Failure modes enumerated in the axis note (§3): panic → deferred rollback; process death →
Postgres aborts; failed audit insert → whole tx rolls back (fail-closed, desired); context cancellation
does **not** auto-rollback in pgx (`tx.go` warns) so code must `defer tx.Rollback(ctx)` and roll back with
a live context.

**Outbox deferral.** The M1.5 DoD mentions only the audit row; the outbox rows/events are the M1.7 row
(`MILESTONES.md:122,124`), and D008 §4 says "the outbox row is written by directory when a subject fires
(M1.7)" (`008:111-112`). D008 §1 lists a "directory-owned outbox" at M1.5 (`008:46`), which the axis note
reads as recording the **ownership decision**, not mandating the table. Recommendation: M1.5 ships the
idempotency table + `RecordAudit` and **no** `directory.outbox`; M1.7 adds `000005_directory_outbox` + relay.
The M0 `demo_*` scaffolding (`POST /v1/demo/probe`, `demo.v1.probe.hit`, `demo_probes`, gateway variadic
wiring) must be removed at M1.5 (`006-outbox-audit-demo.md:239-243`, D008:66-68) — "anything `demo_*`
present at M1's gate is a failed gate".

## 4. Error model + optimistic concurrency

Adopt RFC 9457 `application/problem+json` (obsolesces RFC 7807, same wire format): members `type`,
`title`, `status`, `detail`, `instance`; unknown extension members must be ignored
([RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html), Primary). Add a stable `code` extension and an
`errors[]` array of `{pointer, detail}` using JSON Pointer (RFC 6901) for body-field validation — the
pattern RFC 9457's own example and JSON:API both use. Borrow AIP-193's discipline that the machine code
is the contract and the human `message` must not leak internals ([AIP-193](https://google.aip.org/193),
Primary). Status mapping: malformed JSON → 400; semantic validation → 422 (RFC 9457's example pairs 422
with `errors[]`); missing → 404; duplicate/concurrent/idempotency mismatch → 409 (or 422 per the
idempotency axis); permission-before-existence → 403 (deny-closed); unknown → 500 with DB detail to
`slog` only. Never echo a rejected secret/invalid value or a stack trace (OWASP API Top 10).

**Optimistic concurrency: defer.** The canonical mechanism is `ETag`/`If-Match` → 412
([AIP-154](https://google.aip.dev/154)), whose exact Postgres implementation is a monotonic `bigint
version` column incremented per write (a bare `updated_at` is weaker because two same-timestamp updates
collide). M1 operates on a single trusted dev-only actor and has no version column; adding one now is
speculative (STRUCTURE rule 10). Document the deferral + the intended `version`-column approach so a later
milestone adds it without a wire break.

---

## 5. Cross-axis reconciliation

- **Idempotency vs one-tx:** the key row must be in the same tx as the business+audit rows (so replay
  reflects a committed mutation), which forces the 409-on-concurrent decision rather than a
  check-then-act cache. Chosen mechanism is Postgres unique-constraint atomicity.
- **Audit seam vs outbox deferral:** D008 names both `Record` and `RecordAudit`; directory must depend on
  the **audit-only** `RecordAudit` (and, at M1.5, write no outbox at all) so it never writes
  `audit.outbox`. `Record` stays on the concrete store for audit's own outbox path.
- **"Zero deps" `contract/`.** `STRUCTURE.md:28` says zero deps; `audit/contract/entry.go:1-3` clarifies
  "zero **cross-module** deps". Putting `pgx.Tx` in `contract` is permissible under that reading and
  invisible to the boundary script; confirm with the user (§8).
- **Error contract overlap.** Both the idempotency axis and the error axis land on RFC 9457 (problem+json
  carrying 400/409/422), so the error model is settled once and reused by the idempotency layer.

## 6. Open questions for design 012 §8

Each carries a recommended answer (research-backed) for the user to confirm:

1. **Outbox at M1.5 vs M1.7** — defer to M1.7 (DoD + rule 10). D008 §1 appears to conflict; confirm the
   "ownership decision, not the table" reading.
2. **Audit seam shape** — `audit/contract.AuditRecorder` with `RecordAudit(ctx, pgx.Tx, Entry) error`,
   `*audit.Store` structural, injected by `cmd`. Confirm `pgx.Tx` in `contract/` is the intended "zero
   cross-module deps" reading.
3. **Concurrent duplicate** — 409 (IETF) vs Stripe-style not-cached-retryable vs single-flight wait.
   Recommend 409.
4. **Replay strictness** — store & replay the exact response bytes (Stripe) vs replay-equivalent/current
   (Google) — recommend storing the recorded response (status+body) so replay is stable, satisfying the
   DoD "replayed idempotency key returns same result".
5. **Idempotency key scope/required-ness** — `(tenant_id, operation, key)`, required on all mutating
   `POST`/`PATCH`; is DELETE idempotent-by-definition (no key, like Stripe) or does soft-delete-as-action
   need one? Recommend: require on `POST`/`PATCH`; `:verb` actions are `POST` ⇒ keyed.
6. **Update verb** — `PATCH` partial, no `PUT`. Confirm merge semantics (JSON merge-patch vs
   explicit-field presence).
7. **List envelope shape** — object envelope now (`{items|value, next_page_token/nextLink, total_size}`)
   with `limit`/`offset` for M1. Confirm.
8. **Delete/missing semantics** — soft-delete deleting a missing/already-deleted resource: 204 idempotent
   (Azure/Zitadel) vs 404 (Google without `allow_missing`). Recommend 204 for a status transition that is
   already terminal.
9. **Membership path** — nested `/groups/{id}/memberships` (+ `/{user_id}`) vs flat `/memberships`. The
   nested form matches upstream ergonomics while the first-class id rides on the resource.
10. **Attribute "CRUD"** — what M1.5 actually exposes for "attributes": attribute-schema publish/get/list
    versions (`POST|GET /attribute-schemas`, `GET .../active`) vs per-user metadata update. No upstream
    precedent.
11. **Error format** — RFC 9457 + `code` + `errors[]`; confirm `code` names (closed set in
    `error-concurrency.md` §Logging: `invalid_request`, `validation_failed`, `not_found`, `already_exists`,
    `idempotency_conflict`, `precondition_failed`, `internal`).
12. **ETag/If-Match** — defer; document `version`-column intent.
13. **`docs/openapi/directory.yaml`** — create now vs at M5 console. Recommend writing/refreshing it
    alongside 012 if the design pins the wire contract (OpenAPI-first), else defer with a note.

## 7. Source pins

- Repo: `docs/designs/M1-identity-directory/008-identity-directory.md` (§1/§2/§3/§4/§7.2/§8),
  `009-directory-data-model.md`, `MILESTONES.md:122,124`, `docs/STRUCTURE.md:57-74,87,118,130`,
  `scripts/check-boundaries.sh:72-81`.
- `upstream=keycloak@3c612ce66a38840ca6707bf31f101fae58946f42`
  (`UsersResource.java:143,286`, `UserResource.java:195,727,1214`, `GroupsResource.java:93`).
- `upstream=kratos@b86338da04a040247a07f46100a86dcfb3875909` (`identity/handler.go:50-52,764,1067,1169,1269`;
  `oryx/pagination/pagepagination/pagination.go:22,26`).
- `upstream=zitadel@8a54a2a0c611b244a282bab70060e6e9bc7cfce3` (`API_DESIGN.md:254,255,265,371-372`;
  `user_service.proto:136,533,616,678`).
- `draft-ietf-httpapi-idempotency-key-header-07` (expired/archived 2026-04-18); RFC 9457/9110/6585/6901/8941;
  Google AIP-131/132/133/134/135/136/154/155/158/193; Azure REST API Guidelines (vNext); Postgres 18
  `INSERT`/`tx`; pgx v5.9.2 `tx.go`; Stripe idempotency docs; AWS EC2 idempotency; OWASP Multi-Tenant +
  API Security Top 10 2023.

## 8. Gaps

- No normative RFC for `Idempotency-Key`; the draft is expired/archived, so conformance is self-defined.
- No primary source gives a **recommended TTL** for enterprise admin APIs (only vendors: Stripe/Privy 24h);
  no authoritative retention/growth benchmark for the idempotency table.
- No upstream IAM admin API documents an `Idempotency-Key` — no IAM precedent to imitate.
- No upstream models membership as a first-class REST resource with its own id; no upstream analog for
  Asmita's versioned attribute-schema CRUD.
- Stripe's exact concurrency-lock mechanism is from a third-party blog (Low tier), not Stripe.
- Whether `directory`'s tests will use a minimal `Execer` capture-fake is unproven (repo tests against real
  Postgres, no `testify`).
- Whether M2/M3 need the same recorder seam is unknown; per-consumer interfaces should be evaluated then.