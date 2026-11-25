# Technical research — registration, attribute collection, and the self-service account centre

- **Date**: 2026-11-11 (started 2026-11-10)
- **Type**: `technical`
- **Scope**: design inputs for **`032e-registration-selfservice.md`** (slice **S4** of the reopened
  M2.4/M2.5 umbrella `032`) — registration start (A6), schema-driven attribute collection (A7),
  account recovery (A11/A12), the self-service write paths (B2/B3/B4), and the account lifecycle
  surfaces (B8/B9/B10).
- **Style**: follows `2026-10-22-technical-authn-credential-mfa-seams.md` — axes with key findings,
  recommended decisions for Asmita, open questions, and a source table; every non-obvious claim
  cites a local `file:line` (repo or the pinned upstream clones in `.refs/`) or a URL.
- **Existing research this report does NOT re-open** (it is cited as normative authority by
  already-approved designs — `032` D-S6): `2026-10-22-technical-authn-credential-mfa-seams.md`
  axes 1–4, in particular **R4.4** (`AttributeSchemaReader`/`AttributeValidator`) and **R4.5**
  (`directory/contract.UserWriter.Create`), plus `2026-10-17-product-self-service-ux-patterns.md`
  and `2026-10-17-product-authn-flow-ux-patterns.md` for UX patterns. This report covers what those
  leave open.
- **Standing decisions this report does NOT re-open**: the directory owns credentials + identifiers;
  the TOTP secret stays in `authn`; step state is server-side on `authn.auth_requests`; every policy
  decision reads `tenantconfig.Effective`; `032a` §8 Q1 (verified-identifier enforcement is a
  tenant-config key, **default false**) and Q3 (`@` rejected in usernames with UI helper text).
- **Local upstream references**: `.refs/kratos`, `.refs/zitadel`, `.refs/keycloak`.
- **Assumptions**: type=technical; scope=Asmita repo + pinned upstream IAM codebases + their docs
  and the governing standards; goal=decisions for the `032e` design doc; constraints=STRUCTURE
  small-libs policy (stdlib-first, no framework deps), module boundaries via `contract`, idempotent
  SQL, deny-closed seams, env-only config.
- **Methodology note**: the intended 4-agent parallel fan-out was **not runnable** — all four
  sub-agent calls failed on the provider's free-usage limit (same failure mode as the `033`
  implementation-critic session). Research therefore ran **in-session**: evidence read directly from
  the pinned `.refs/` clones and the repo, with web search used only for the standards layer
  (NIST SP 800-63B-4, OWASP ASVS 5.0, OWASP cheat sheets, ICO/EDPB). Confidence tiers are marked
  per source; claims resting on a single low-tier source are flagged.

---

## Why We're Researching This

### Problem statement

M2.5's own *Done when* — "flows collect profile attributes per schema; validation rejections are
server-side and safe" — is still unmet, and the last slice that can deliver it (`032e`) cannot be
designed from what exists. Concretely: `registerSubmit` answers `501 not_implemented`
(`modules/authn/internal/flows/handler.go:160`), `handleRecover` is a terminal error page
(`handler.go:163-167`), the attribute-schema reader behind the registration form is a
**never-implemented interface** (`modules/authn/internal/flows/interfaces.go:17-19`, wired but
unused at `:118`), and `directory/contract` has **no writer seam at all** — only `CreateUserRequest`
as a DTO (`modules/directory/contract/dto.go:23-30`), so authn cannot create a user across the
module boundary. On top of that the repository has **no delivery channel**: no SMTP, no mailer, no
notification package anywhere in `modules/`, `libs/` or `cmd/`, which makes account recovery
(A11/A12) — a flow whose entire purpose is to hand a secret to a verified channel — structurally
undesignable without first deciding *how* a secret leaves the system. The account centre that
`033` opened (`/account`, `/account/authenticator`, `/account/backup-codes`) has no profile,
password, identifier, session, grant or danger-zone pages behind it, and B10's confirmation ladder
depends on a pending-deletion state (`restore_until`) that **does not exist in the schema**
(`spec.md` §7 lists the column as an unmet `M1.2` prerequisite; `022c` §144–150 documents the gap
explicitly).

### Value

Resolving these questions lets `032e` be written as an implementation-ready design rather than a
list of guesses, and it delivers the two things Part 3's proof gate explicitly demands: that
**registration collects attributes per the tenant's schema with server-side validation as the only
authority**, and that the account surface a user lands on after the OIDC round-trip actually
works. It also closes three long-standing carry-forwards (the `032a` §8 Q1 verified-identifier key,
the `032d`/`033` A13 step-up set extension, and the `033` §1.2 `WithCurrentSessionID` wiring), and
it turns `M2.5` from `[~]` to `[x]`, which unblocks the user-set reopen order **M2.7 → M2.8**.

### Criticality & priority

Blast radius if the decisions are wrong or missing: recovery designed without a delivery seam ships
a page that leaks nothing and delivers nothing (a dead flow) — and fails NIST SP 800-63B-4 §4.2.3,
which makes the notification a **SHALL**, not a nicety; a `UserWriter` that does not create user +
identifiers + credentials + attributes + outbox + audit in **one** directory transaction breaks
STRUCTURE rules 2/3 and produces partial identities; a profile editor that wrote `app_metadata`
would let a self-service user escalate their own authorization data (the M1.3 trust split); and a
danger zone built without the pending-deletion state would delete accounts irreversibly with no
restore window. Priority: this is the **last slice of the blocking spine** for Part 3 — `M2.5`
(*Depends* UX.6, 1.3, 2.2 → *Done when* "flows collect profile attributes per schema; validation
rejections are server-side and safe"), sequenced by user decision 2026-11-04 after `033`, before
`M2.7`.

---

## 1. Axis 1 — account recovery and identifier verification: the delivery channel

### Key findings

**F1.1 — Asmita has no delivery channel whatsoever, and this is a hard standards failure, not a
nice-to-have.** A repository-wide search for `smtp`, `Mailer`, `SendEmail`, or any notification
package across `modules/`, `libs/` and `cmd/` returns only `net/mail` *address parsing* helpers
(`modules/directory/internal/attributeschema/validate.go:6`, `modules/directory/internal/identifiers/normalize.go:5`)
and a `net/mail`-free SMTP-free design. There is no way for a secret to leave the process except by
being rendered in a response — and rendering a recovery secret in a response is exactly the
enumeration and leakage surface the flow exists to avoid. NIST SP 800-63B-4 §4.2.3 makes this
normative: "In all cases, account recovery SHALL cause a notification to be sent to the subscriber
or their designee", and §4.6 adds that events requiring notification "SHALL cause a notification to
be sent to the notification addresses stored in the subscriber account"
[Source](https://pages.nist.gov/800-63-4/sp800-63b/events/) (accessed 2026-11-11, confidence: High,
tier: Primary). The design must therefore either build a channel or consciously scope recovery out.

**F1.2 — All three references separate *token issuance* from *transport* behind a one-method
interface, and none of them makes the transport a hard dependency of the flow.** Kratos defines
`courier.Channel` as exactly two methods — `ID() string` and `Dispatch(ctx, msg) error`
(`.refs/kratos/courier/channel.go:10-13`) — with three implementations shipped side by side:
`smtp_channel.go`, `http_channel.go`, and a `courier/stub/` package. Dispatch is **asynchronous
from a database queue**: a `courier.Message` row carries `NID` (tenant), `Type` and `TemplateType`
(`.refs/kratos/courier/message.go:171-187`), and `courier.Work(ctx)` polls and delivers
(`.refs/kratos/courier/courier.go:75`). Zitadel is the same shape one level up: a
`channels.NotificationChannel` interface consumed through an ordered `senders.Chain`
(`.refs/zitadel/internal/notification/channels.go`, `senders/chain.go:5-22`). This suggests the seam,
not the transport, is the design object — the pattern is interface + registry + default, which is
already Asmita's STRUCTURE rule 5.

**F1.3 — Zitadel ships a log/stdout sink as a first-class, always-on default channel: direct
evidence for a dev default rather than a "stub".** `senders/debugChannels` appends **both** a
filesystem channel and a `log.InitStdoutChannel` whenever those providers are configured
(`.refs/zitadel/internal/notification/senders/debug.go:11-31`), and `EmailChannels` builds
SMTP only `if emailConfig.SMTPConfig != nil`, webhook only `if emailConfig.WebhookConfig != nil`,
then unconditionally appends the debug channels (`senders/email.go:34-56`). In other words: a real
transport is opt-in and its absence degrades to a log sink **without breaking the flow**. Kratos's
mirror-image knob is `notify_unknown_recipients`, default `false`, for both recovery and verification
(`.refs/kratos/embedx/config.schema.json`, `selfservice.flows.recovery.notify_unknown_recipients`)
— an anti-enumeration *option* that is off by default, with the "email an unknown address anyway"
path explicitly gated behind a separate invalid-dispatch flag
(`selfservice/strategy/code/code_sender.go:226,253`).

**F1.4 — The recovery token store shape is settled and small: HMAC at rest, one-time, expiring,
tenant- and flow-bound, with a distinguishable admin-issued type.** Kratos's `identity_recovery_codes`
row carries `CodeHMAC` (never the plaintext), a nullable `UsedAt`, `ExpiresAt`, `IssuedAt`,
`RecoveryAddressID`, `FlowID`, `NID` (network/tenant) and `IdentityID`, plus a `CodeType` that
distinguishes `RecoveryCodeTypeAdmin` from `RecoveryCodeTypeSelfService`
(`.refs/kratos/selfservice/strategy/code/code_recovery.go:70-140`). Consumption goes through one
shared predicate: an expired code reports **not found**, an already-used code reports **already
used** (`code_recovery.go:54-63`). The admin-vs-selfservice distinction matters for Asmita because
ASVS 5.0 V6.4.6 requires that an administrator can *initiate* a reset but must never be able to
*choose* the user's password — a distinction only expressible if the two issuance paths are typed
[Source](https://raw.githubusercontent.com/OWASP/ASVS/v5.0.0/5.0/OWASP_Application_Security_Verification_Standard_5.0.0_en.pdf)
(accessed 2026-11-11, confidence: High, tier: Primary).

**F1.5 — Lifespan is a policy value, and the two reasonable defaults are 1 hour and 24 hours.**
Kratos defaults both the recovery *flow* lifespan and the code/link *method* lifespan to `1h`
(`driver/config/config.go:1374-1375` and `:1390-1391`; schema defaults in
`embedx/config.schema.json`). NIST is stricter and more specific for the channel Asmita would use:
an issued recovery code sent to **an email address** is "valid for at most … 24 hours", while text
message or voice get 10 minutes and post 21–30 days; the code itself "SHALL include at least six
decimal digits (or equivalent) from an approved random bit generator" and its verification "SHALL
be subject to the throttling requirements in Sec. 3.2.2"
[Source](https://pages.nist.gov/800-63-4/sp800-63b/events/) (accessed 2026-11-11, confidence: High,
tier: Primary). NIST also requires that a recovery address not proven during identity proofing
"SHALL be verified" first, by sending a confirmation code and establishing the address only "after
the subscriber provides the correct confirmation code".

**F1.6 — The OWASP request-side contract is fully specified and does not depend on having a
mailer.** The Forgot Password cheat sheet requires a **consistent message for existent and
non-existent accounts**, a **uniform response time** (explicitly warning that "the same logic is
followed, instead of using a quick exit method"), a **side channel** for the reset method, CSPRNG
tokens that are long, **stored securely**, **single use**, expiring, and — critically for the
request page — "**Do not make a change to the account until a valid token is presented, such as
locking out the account**", plus per-account rate limiting, and **no account lockout** in response
to forgotten-password traffic (which would let an attacker deny access to known usernames)
[Source](https://cheatsheetseries.owasp.org/cheatsheets/Forgot_Password_Cheat_Sheet.html) (accessed
2026-11-11, confidence: High, tier: Established). Every one of these except the side-channel delivery
itself is implementable today; the uniform-timing requirement is the reason a design must not
short-circuit the "no such account" branch.

**F1.7 — Recovery cannot bypass MFA, and a post-recovery session purge is a SHOULD-grade expectation.**
ASVS 5.0 V6.4.3 requires "a secure process for resetting a forgotten password … that does not
bypass any enabled multi-factor authentication mechanisms" (L2/L3), and V7.4.3 requires giving the
user "the option to terminate all other active sessions after a successful change or removal of any
authentication factor (including password change via reset or recovery)" (L2)
[Source](https://raw.githubusercontent.com/OWASP/ASVS/v5.0.0/5.0/OWASP_Application_Security_Verification_Standard_5.0.0_en.pdf)
(accessed 2026-11-11, confidence: High, tier: Primary). `021c` §A12 already draws the post-recovery
"Sign out other devices / Not now" prompt, and Asmita already owns `SessionWriter.RevokeAllOthers`
(`modules/authn/contract/session.go:51-57`) — so this is a wiring decision, not new machinery.
NIST §4.2.3's "account recovery SHALL cause a notification" plus §4.1.2.1's requirement to notify
via "a mechanism independent of the transaction binding the new authenticator" together mean the
notification is part of the security control, not the UX.

**F1.8 — A password *replacement* while another authenticator still works is binding, not
recovery — which keeps A11/A12's blast radius small.** NIST SP 800-63B-4 states plainly that
"Replacement of a forgotten password where the subscriber can authenticate with one or more other
authenticators is considered to be the binding of a new authenticator (see Sec. 4.1.2.1) rather
than account recovery"
[Source](https://pages.nist.gov/800-63-4/sp800-63b/events/) (accessed 2026-11-11, confidence: High,
tier: Primary). This suggests Asmita can scope A11/A12 as *issued-code recovery to a registered
email* without also having to build saved recovery codes, recovery contacts or repeated identity
proofing — the four NIST method classes — in this slice.

### Recommended decisions for Asmita

**R1.1 — Build the seam now, the transport later: a narrow `Notification` SPI with a log sink as the
default implementation.** Interface: `type Notifier interface { Notify(ctx context.Context, msg
Notification) error }`, registered through the existing SPI/registry pattern, default = a
structured-log sink that writes the message type and destination **but never the secret or the
link**. Evidence: zitadel's always-appended `debugChannels` (`senders/debug.go:11-31`) is exactly
this posture, and kratos ships a `courier/stub/` beside the real channels. Cost: zero new
dependencies (the future SMTP implementation can be `net/smtp` from the standard library, keeping
the small-libs policy intact), no new env secrets in v1. What it costs honestly: **NIST §4.2.3's
SHALL is not satisfied by a log sink** — so the design must state that delivery is a *transport
concern* whose real implementation is a follow-on, and that the flow is written against a seam such
that adding SMTP is a wiring change.

**R1.2 — Issue a one-time *code*, not a link, in v1, stored HMAC-hashed with a 24-hour TTL.** The
code is bound to `tenant_id` + `subject` + the destination identifier + `issued_at`/`expires_at`/
`used_at`, single-use, and consumed through one predicate that reports *not found* for expired and
*already used* for consumed — kratos's `validateOneTimeCode` shape (`code_recovery.go:54-63`). The
24-hour TTL is NIST's email ceiling, which is the more defensible number against the 1-hour kratos
default for an enterprise IAM posture. Rate-limit verification attempts per `tenant‖identifier`
through the existing `modules/authn/internal/ratelimit` package (already used for login, MFA and
reauth) rather than adding throttling state.

**R1.3 — The A11 request handler must be uniform end-to-end: same copy, same status, same timing,
no account mutation, no lockout.** Do the resolution work identically on both branches (resolve →
if found, issue + enqueue; if not found, still perform a comparable amount of work), never take the
quick exit OWASP warns about, and never flip any account state until the code is presented
(OASP Forgot Password). Reuse the existing `ratelimit` package with a **separate limiter instance**
(key space `tenant‖identifier`), following the `032d`/`033` precedent of one limiter instance per
surface.

**R1.4 — Post-recovery, offer (do not force) "sign out other devices", pre-checked.** ASVS V7.4.3
requires the *option*; `021c` §A12 draws it; `SessionWriter.RevokeAllOthers` already exists with
owner scoping (`modules/authn/internal/opstorage/sessionops.go`). Default-checked on the recovery
path because compromise is the reason the user is there.

**R1.5 — Type admin-initiated and self-service issuance separately from day one.** Kratos's
`CodeType` enum (`code_recovery.go:34-38`) is the reason an admin can trigger a reset without ever
knowing the password (ASVS V6.4.6). One `authn.recovery_codes`-class table with a `kind` column
costs nothing now and avoids a migration later.

### Open questions (for the design doc / user)

1. **Does `032e` ship A11/A12 at all, given no transport exists?** Options: **(A)** build the flow
   against the `Notifier` seam with a log-sink default (recommended — the flow, store, rate limits
   and enumeration safety all ship and are testable; SMTP is a later wiring change) — the residual
   is that a real user cannot self-serve recovery until a transport lands; **(B)** build an SMTP
   transport now (costs a new env config surface and dev-env work, and collides with the "no
   secrets but env" rule only insofar as SMTP credentials must live in env); **(C)** defer A11/A12
   entirely and rely on admin-initiated reset (cheapest, but leaves `spec.md` §5.1 `A-recovery`
   unmet and pushes an OWASP-listed must-have out of M2.5); **(D)** render the code to the
   operator's console only in dev posture (unsafe in prod if ever left on).

   **ANSWERED by the user (2026-11-11): Option A — ship the `Notifier` seam with a log-sink
   default and defer SMTP.** The seam, store, TTL, one-time consume, rate limits and
   enumeration-safety controls all land in `032e`; the default sink is a structured log that
   **never prints the code or the link**; SMTP is a later wiring change (zitadel `debugChannels`
   precedent, zero new dependencies, no new env secret in v1). **Recorded residual:** NIST
   SP 800-63B-4 §4.2.3's notification SHALL is *not* satisfied by a log sink — the `032e` design
   must state this as an accepted, transport-scoped gap, and the `M2.5` Done-when evidence must not
   claim NIST recovery-notification compliance until a transport lands.

   **REVISED by the user (2026-11-11, same session): SMTP moves INTO `032e` scope.** Offered and
   confirmed — *"you can use mailhog container for dev env"* → answer **"Build SMTP now, mail
   container in dev"**. The seam now ships **two** implementations: (1) the structured-log sink,
   still the **default** (chosen when `SMTP_ADDR` is unset, never prints the secret — so a
   deployment with no mail config stays safe and the flow never fails closed into a dead end), and
   (2) SMTP over the standard library's `net/smtp` — **zero new Go dependencies**, so the small-libs
   policy holds. Dev env gains a mail-catching container in `deployments/compose/compose.yaml`
   following the existing `redis` (dev-only, ephemeral, no volume) / `jaeger` (profile) precedent,
   plus `STRUCTURE.md` §5 env rows. **Consequence:** NIST §4.2.3's SHALL *is* satisfiable wherever
   `SMTP_ADDR` is configured, and `A-recovery`'s acceptance (`spec.md` §5.1 — "recovery round-trip")
   becomes provable against a real message via the container's REST API rather than a log line.
   **This does NOT reopen the A6 activation decision** (user, same exchange): activation stays
   immediate with `verified=false`; the verification *gate* remains deferred even though the
   transport now exists — re-gating it is a separate product call, not an implied consequence.

   **Container image: Mailpit, not MailHog** (user answer 2026-11-11). Evidence gathered before
   committing a dependency: `mailhog/mailhog` last released **v1.0.1 (2020-08)**, default branch
   untouched since **2022-08**, and carries an **unfixed stored XSS** in its web UI (Exploit-DB
   50971) that executes script in whoever opens a captured email — material because the inbox
   renders captured HTML. `axllent/mailpit` is the maintained drop-in: **identical default ports**
   (SMTP `1025`, UI+API `8025`), v1.33.0 released 2026-10-31, actively patched, MIT, and its
   `GET /api/v1/messages` REST API is the assertion surface for the round-trip test. It replaces
   MailHog in Laravel Sail and DDEV. The compose change is therefore the image name only.
2. **Recovery code vs recovery link?** Code (recommended: no token in a URL, no `Referer` leak,
   matches `021c` §A12's combined verify+reset screen) vs link (faster UX, needs
   `Referrer-Policy: no-referrer`, which `032b`'s `SecurityHeaders` already sets).
3. **TTL: 1 hour (kratos default) or 24 hours (NIST's email ceiling)?** Recommended: **24 hours**,
   exposed as a tenant-config key so a stricter tenant can lower it.
4. **Is a recovery address allowed to exist unverified?** Recommended: **no** — register the
   `032a` §8 Q1 tenant key (default `false` enforcement) in this slice so that tenants can later
   require a verified identifier, because this slice is the first producer of the `verified` flag
   on the self-service path.

---

## 2. Axis 2 — registration start (A6) and schema-driven attribute collection (A7)

### Key findings

**F2.1 — The registration handler is a two-line stub with a schema fetch it cannot use.**
`registerForm` calls `h.deps.AttrSchema.GetActiveSchema(...)` and then discards the result behind a
`// TODO: parse schema for form rendering` (`modules/authn/internal/flows/handler.go:131-141`);
`registerSubmit` parses the form, comments "Server-side validation only for attributes (A7)", and
returns `501 not_implemented` (`handler.go:153-161`). The `flows.AttrSchema` seam returns raw
`[]byte` and **has no implementation anywhere** (`interfaces.go:17-19`, wired at `:118`).

**F2.2 — Kratos resolves the identity schema server-side and decodes the submission against it;
the client never supplies the schema.** `password/registration.go:99-101` fetches
`f.IdentitySchema.URL(ctx, s.d.Config())`, then `s.decode(&p, r, ds)` (`:104-106`) validates the
body against that server-held document; a missing password becomes
`schema.NewRequiredError("#/password", "password")` (`:121`) — a **per-field structured error**, not
a bulk failure. This is the behaviour `spec.md` §5.1 `A-attr` demands ("server-side validation is
the only authority") and it already matches `attributeschema.ValidateBag`'s `(map, []error)` shape
(`modules/directory/internal/attributeschema/validate.go:30`).

**F2.3 — The compiled schema struct cannot cross the module boundary as-is, because it embeds a
compiled regular expression.** `Schema{Attributes []*Attr}` with
`Attr{Name, Bag, Kind, Required, Sensitive, WritableBy, ReadableBy, DisplayName, Description, Rules,
Default}` lives in `modules/directory/internal/attributeschema/types.go:99-120`, and `Rules` holds
`Pattern *regexp.Regexp` (`types.go:84-97`). Two consequences: the type is `internal/`, and even if
it were exported it is not a serializable projection. **The seam therefore cannot return the
compiled schema — it must return a rendering projection and keep validation directory-side.** This
sharpens research R4.4, which sketched `ActiveSchema(ctx, tenant) ([]byte)`; returning the raw spec
document instead would push the compiler across the boundary, which M1.3's "the schema never leaves
the directory" posture forbids.

**F2.4 — The directory already has exactly the validation entry point the seam needs, including its
error shape.** `httpapi/attrs.go:20-55` `validateAndMerge(ctx, tx, bag, existing, input)` does:
`Schema.GetActiveTx` → `attributeschema.Compile(ver.Spec, …)` → unmarshal both bags →
`schema.ValidateBag(bag, existingMap, inputMap)` → `fieldErrors(errs)`, returning
`(json.RawMessage, []FieldError, error)`. `FieldError{Pointer, Detail}` plus `unprocessable(...)`
and `mapAttrErr` are the existing 422 vocabulary (`httpapi/support.go`). The contract seam should
return **this** vocabulary, not invent a second one.

**F2.5 — `createUser` already performs the entire one-transaction registration sequence — the risk
is divergence, not absence.** `httpapi/users.go:23-99` runs, inside one `h.begin(ctx)` transaction:
email/name validation → `validateAndMerge` for **both** bags → `FindActiveUserByEmail` conflict
check → `InsertUser` → `Identifiers.EnsureTx` → `Creds.SetPasswordTx` → `recordMutation` (which
appends the outbox row **and** the audit row sharing one `event_id`, `support.go:91-125`). That is
STRUCTURE rules 2/3 already satisfied. If `UserWriter.Create` were written separately, the
self-service path and the admin path would drift — a duplication defect an implementation critic
would flag.

**F2.6 — `CreateUserRequest` carries `AppMetadata`, so a self-registration seam built on it would
hand a self-service caller an authorization-data write.** `contract/dto.go:23-30` includes
`AppMetadata json.RawMessage`. Registration must **not** accept it. The M1.3 trust split (MILESTONES
M1.3, "user_metadata vs app_metadata trust split") is what keeps `app_metadata` admin-owned; the
seam should make the escalation structurally impossible rather than filtering it in a handler.

**F2.7 — Password policy is already directory-owned and enforced at set-time; authn must not
reimplement it.** `credentials/store.go:58` parses the per-tenant `tenants.password_policy`
document through `passwordpolicy.Parse` (deny-closed: unknown keys rejected, `null` is not missing,
defaults 15/64 with the deny-list on — `passwordpolicy/policy.go:20-45`), and `SetPasswordTx`
enforces it. HTTP failures map to 422 with the specific rule via `mapPasswordErr`
(`support.go:150-157`). NIST/ASVS corroborate the baseline: ASVS 5.0 V6.2.1 recommends 15
characters, V6.2.4 requires a top-3000 common-password check, V6.2.9 requires ≥64 permitted — all
three already encoded in `passwordpolicy`.

**F2.8 — The `verified` flag has an actual producer today, and it is the *admin* path.**
`Identifiers.EnsureTx(ctx, tx, tenantID, region, userID, type, raw, verified bool)`
(`identifiers/store.go:35,73`) takes the flag explicitly, and the admin create path passes `true`
(`httpapi/users.go:83`). Nothing on a self-service path writes it. This means the `032a` §8 Q1 key
("verified-identifier enforcement is tenant-configurable, default false") currently has a
*producer side* (admin) and needs a *consumer side* (the login gate) plus a truthful
self-registration value — self-registration, having proved nothing, should insert `false`.

**F2.9 — `libs/ui` has a display component for attributes but no schema-driven *form* component.**
`AttributeList`/`a-attribute-list` exists with `Attr{Name, Value, Sensitivity}` and a
reveal/redact affordance (`libs/ui/components.go:396-407`) — that serves B2's **read** side. There
is no component that renders an input from a `Kind`/`Required`/`Rules` descriptor, which A7 and B2's
edit side both need. Because `020b` §3's component inventory is an approved list, adding one
requires an `020b` amendment — with clear precedent (A5 `.a-form`, A6 `.a-identity`, A7 in `032c`;
A4 `alertdialog` in S1b).

**F2.10 — Rate limiting and CSRF infrastructure for registration already exist.**
`modules/authn/internal/ratelimit` backs three separate limiter instances in `flows.Deps`
(`LoginLimiter`, `MFALimiter`, `ReauthLimiter` — `interfaces.go:137-143`), so registration is a
fourth *instance* rather than a new package. CSRF/origin defence is the existing Origin/Referer
403 (D6) plus `ui.SecurityHeaders`, which `032c` wrapped once around the whole flows handler
(`032c` §5.311), covering `/register` automatically.

### Recommended decisions for Asmita

**R2.1 — Two `directory/contract` seams, each returning a projection rather than the schema.**

```go
// FieldDescriptor is the RENDERING projection of one compiled attribute.
// The compiled schema itself (internal/attributeschema.Schema, which embeds
// *regexp.Regexp) never crosses the boundary; validation stays directory-side.
type FieldDescriptor struct {
    Name        string   `json:"name"`
    Bag         string   `json:"bag"`   // "user_metadata" | "app_metadata"
    Kind        string   `json:"kind"`  // attributeschema.Kind.String()
    Required    bool     `json:"required"`
    Sensitive   bool     `json:"sensitive"`
    WritableBy  string   `json:"writable_by"` // "admin" | "self" | "none"
    DisplayName string   `json:"display_name"`
    Description string   `json:"description,omitempty"`
    Enum        []string `json:"enum,omitempty"`
    MinLength   int      `json:"min_length,omitempty"`
    MaxLength   int      `json:"max_length,omitempty"`
    PatternText string   `json:"pattern,omitempty"` // display/hint only — NEVER the validator
    Default     json.RawMessage `json:"default,omitempty"`
}

type FieldError struct { Pointer string `json:"pointer"`; Detail string `json:"detail"` }

type AttributeSchema interface {
    // Fields returns the tenant's active schema projected for rendering,
    // in declaration order. Deny-closed: an error yields no form, never an empty one.
    Fields(ctx context.Context, tenantID string) ([]FieldDescriptor, error)
    // Validate applies the active schema server-side and returns the accepted bag
    // plus per-field rule errors. THE ONLY VALIDATION AUTHORITY (M1.3).
    Validate(ctx context.Context, tenantID, bag string, existing, input map[string]json.RawMessage) (accepted map[string]json.RawMessage, fieldErrs []FieldError, err error)
}

type UserWriter interface {
    // CreateSelf registers a user from the registration form in ONE directory
    // transaction (user + identifiers + credentials + user_metadata + outbox +
    // audit). AppMetadata is deliberately absent from every self-service method.
    CreateSelf(ctx context.Context, tenantID, region string, req CreateUserSelfRequest) (subject string, err error)
    UpdateProfile(ctx context.Context, tenantID, region, subject string, input map[string]json.RawMessage) error
    SetPassword(ctx context.Context, tenantID, region, subject, newPassword string) error
}
```

*Why a projection rather than `[]byte`* (refining R4.4 rather than contradicting it): the compiled
schema embeds a `*regexp.Regexp` (`F2.3`) and M1.3 forbids the spec document leaving the directory;
the projection gives authn exactly what a form needs and nothing that could be re-run as a
validator. `PatternText` is a display hint whose enforcement is `Validate`'s job — and the design
should say so in a comment so nobody "optimizes" validation into authn.
*Alternatives considered and rejected*: **(a)** return the raw spec `[]byte` and compile in authn —
duplicates the M1.3 compiler, invites drift, and ships the schema document to every render;
**(b)** call the directory's admin HTTP API from authn — a cross-module HTTP call where STRUCTURE
rule 5 requires an in-process contract seam, and `scripts/check-boundaries.sh` only blesses
`/contract` imports; **(c)** move validation into authn — destroys "the schema is the only
authority".

**R2.2 — Extract the shared create sequence into one directory-internal function used by both the
HTTP handler and `UserWriter`.** `createUser` (`httpapi/users.go:23-99`) and `CreateSelf` must call
the same `CreateUserTx(...)`, differing only in: which fields are accepted (`app_metadata`
structurally absent on the self path), what `verified` is passed to `EnsureTx` (`false`), and the
audit actor (`admin` vs `self`). This is the single most important structural decision in the axis —
it converts `F2.5` from a divergence hazard into a shared spine.

**R2.3 — A6 collects email + password only; A7 collects the `WritableBy == self` `user_metadata`
attributes.** This matches `021b` §A6 today ("A6 collects email only" per `032a` §8 Q3 note 4,
which also makes the username input **conditional**) and keeps the staged/progressive-disclosure
shape `021b` §33 draws: A6 creates the minimum, A7 collects the rest. Username stays out until a
product decision says a self-registered tenant needs one — the `@` guard and its UI helper text
already exist for when it arrives.

**R2.4 — Registration carries `verified=false` on identifiers, and this slice registers the
`032a` §8 Q1 tenant key.** The flag now has both a producer (this slice) and a natural consumer
(the login gate), so registering the key with default `false` closes a carry-forward that has been
open since 2026-10-22. Default-off means no behaviour change for any existing tenant.

**R2.5 — A7 rejections must be per-field, 422-class, and never an existence oracle.** Field-existence
disclosure on registration is inherent (the form shows the fields) — the oracle that matters is on
**login**, where no schema-driven field errors exist (research `2026-10-22` F4.2 already says this).
So A7 may safely report `"/given_name: required"`; it must never report anything about whether an
*account* exists. The duplicate-email case is the trap: `FindActiveUserByEmail` → 409 "email
already in use" **is** an enumeration oracle on registration. This needs an explicit decision (see
open question 3).

### Open questions (for the design doc / user)

1. **Does registration require an active `authn.auth_requests` row (an OIDC round-trip), or is
   `/register` standalone?** Options: **(A)** both — when an `authRequestID` is present, finalize
   into the pending authorization (reusing `032c`'s machinery); when absent, create the account and
   PRG the user to `/login` (recommended; `019` §5.1 lists A6 at `GET/POST /t/{tenant}/register`
   with no query dependency); **(B)** OIDC-only — simpler, but then self-registration is
   unreachable outside a client login attempt, which no wireframe assumes.

   **ANSWERED by the user (2026-11-11): Option A — both entry points.** Consequence: the staged
   A6→A7 hand-off needs server-side state in *both* cases, so a new small
   `authn.registration_flows` row is required for the standalone path (the OIDC path carries its
   state on the existing `authn.auth_requests` row per D-S3). The new table mirrors kratos's
   `selfservice_flows_registration` (`.refs/kratos/selfservice/strategy/registration/schema.go` +
   the `selfservice_flows_registration` table) rather than inventing a second step machine.
2. **Does A7 render as a second page (staged) or inline on A6?** `021b` §33 says staged
   (progressive disclosure, minimum-to-create first). Recommended: **staged, per the wireframe**,
   with the attribute values carried server-side on the `auth_requests` row (D-S3: server-side
   state, never a cookie) rather than a hidden form field.
3. **Duplicate email on registration: 409 "already in use", or a uniform non-enumerating response?**
   `createUser` returns `conflict("email already in use")` today (`users.go:66-68`) — fine for an
   *admin*, an oracle for a *self-registering* caller. Options: **(A)** uniform copy + timing, with
   the real signal delivered only through the side channel (recommended, OWASP); **(B)** keep 409
   (better UX, weaker posture); **(C)** make registration email-verified-first, so the flow reveals
   nothing and the message is "check your email" — but this requires a working transport (**R1.1**
   interacts directly here).

   **RESOLVED by the A6 activation decision (2026-11-11): Option A.** Because activation no longer
   waits on a verification code (see `021b` §A6 deviation below), option (C) is unavailable and the
   self-registration path must use the uniform hedge: same copy, same status, same timing for a
   duplicate as for a new address, with the 409/`mapIdentifierErr` path kept for the *admin* API
   only. `021b` §A6's own rationale for needing no hedge (verify-before-activate) is invalidated by
   that decision, so the hedge returns — recorded as a `021b` amendment, not a silent change.
4. **Is `Fields` allowed to include `WritableBy=admin` attributes in the render (greyed out), or
   are they omitted entirely?** Recommended: **omitted** — rendering an admin-only field the user
   cannot set is an invitation to look like a bug, and `019` §5.6's render-time-visibility
   discipline ("an unusable control is not rendered") already sets the precedent.

---

## 3. Axis 3 — the self-service write paths: B2, B3, B4, and the A13 step-up moments

### Key findings

**F3.1 — Kratos's three-way split maps cleanly onto Asmita's two bags, and the mapping is
self-service-safe by construction.** `identity.Identity` carries `Traits` ("The identity is able to
create, modify, and delete traits", `.refs/kratos/identity/identity.go:106,111`), plus
`MetadataPublic` (`:131`) and `MetadataAdmin` (`:134`) — and admin metadata simply **is not part of
the self-service payload**, so privilege escalation through a profile edit is structurally
impossible rather than filtered. Asmita's equivalent is `user_metadata` (self-writable per schema)
versus `app_metadata` (admin-owned), and `F2.6` shows the seam must reproduce that structural
guarantee at the *interface* level.

**F3.2 — The M1.3 schema already encodes the interim rule B2 needs, so M3.4 is not a blocker.**
`Attr.WritableBy` defaults to `PrincipalAdmin` and `ReadableBy` defaults to `WritableBy`
("Keycloak: edit implies view", `attributeschema/types.go:41-43`), with `Principal ∈ {admin, self,
none}` (`:37-45`). Rendering only `bag == user_metadata && writable_by == self` attributes, and
redacting `sensitive` ones per `ReadableBy`, is therefore **already authoritative** — M3.4's
"attribute-level visibility per policy" adds an *authorization* policy layer on top, which M2.5
does not need to render a correct B2 page. `libs/ui`'s `a-attribute-list` already takes a
`Sensitivity` value for reveal/redact (`components.go:396-401`), so the read side needs no new
component.

**F3.3 — The password-change contract is fully specified by ASVS 5.0 and OWASP, and every piece of
it already exists in Asmita except one seam.** ASVS 5.0 requires: users can change their password
V6.2.2; the change requires **current and new** password V6.2.3; the option to terminate all other
active sessions after any authentication-factor change V7.4.3 (L2); session token rotation V7.2.4
[Source](https://raw.githubusercontent.com/OWASP/ASVS/v5.0.0/5.0/OWASP_Application_Security_Verification_Standard_5.0.0_en.pdf)
(accessed 2026-11-11, confidence: High, tier: Primary). The OWASP Authentication cheat sheet
explains *why* current-password verification matters: "a user logs in on a public computer and
forgets to log out … If we don't verify the current password, this other person may be able to
change the password"
[Source](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html) (accessed
2026-11-11, confidence: High, tier: Established). Asmita already has
`CredentialVerifier.VerifyPasswordForSubject` (`contract/credentials.go:31`) — built in `033`
precisely for step-up — and `SessionWriter.RevokeAllOthers` (`contract/session.go:53`).

**F3.4 — The missing piece is a directory-owned password *write* seam; none exists.**
`SetPasswordTx` is `internal/credentials` and reachable only from `httpapi` (`users.go:86`), so B3
(authn) and A12 (authn) cannot set a password across the boundary. This is the same class of gap
`032a` solved for verification, and it belongs in `UserWriter` (`R2.1`).

**F3.5 — The step-up action set for `032e` is enumerable from the wireframes, and `033` already
built the checker.** `021c` §A13's v1 actions are "password change, recovery-email change, MFA
disable, (later) admin elevation", and the file states that "the remaining A13 moments (B3 password
change, B4 recovery email, B5, B10) are `032e`'s to wire"
(`docs/designs/UX-design/021c-recovery-lifecycle.md:191,214`). `033` delivered
`DefaultStepUpChecker` (freshness-based, AAL no longer a shortcut) plus `POST /reauth`, so wiring is
a matter of naming actions, not building a mechanism.

**F3.6 — Identifier change (B4) is the one path where `verified` must move *backwards*, and nothing
today models that.** Changing a login identifier invalidates whatever proof the previous value
carried. `EnsureTx` leaves an existing row's flag untouched on re-Ensure (`identifiers/store.go:68`,
pinned by test `identifiers_integration_test.go:124-140`), which is correct for idempotency but
means **B4 must actively re-insert or update the row with `verified=false`** rather than relying on
`Ensure`. Kratos's analogue is that a changed address returns to
`VerifiableAddressStatusPending` (`.refs/kratos/identity/extension_verification_test.go:53-97`).

**F3.7 — Nothing new is needed for CSRF, headers or PRG.** The Origin/Referer 403 (D6), the
`ui.SecurityHeaders` wrap over the whole flows handler (`032c` §5.311) and the PRG discipline
established in `032c` all already cover `/account/*` — `033` built B6/B7 on exactly these.

### Recommended decisions for Asmita

**R3.1 — B2 interim rule (schema-authoritative, no M3.4 dependency):** render only
`bag == "user_metadata" && writable_by == "self"`; accept writes only to that same set;
never read or write `app_metadata` on the self-service path (structural, via `R2.1`); show
`sensitive` values behind the existing reveal affordance only when `readable_by == "self"`.
Record this in `032e` §8 as a decision *derived from* M1.3 rather than a new policy.

**R3.2 — B3 order of operations:** fresh step-up → `VerifyPasswordForSubject` (uniform
`ErrInvalidCredentials`, no branch disclosure) → `UserWriter.SetPassword` (directory enforces
`tenants.password_policy`, argon2id via `plugins/hasher`) → **offer** `RevokeAllOthers` as a
checkbox (default checked when the entry point was a recovery, per ASVS V7.4.3's "includes password
change via reset or recovery") → in-tx audit + `iam.v1.user.updated`-class outbox row, all in the
directory transaction.

**R3.3 — B4 never auto-verifies:** a changed email/phone/username lands with `verified=false`, and
the row must be explicitly updated (not `Ensure`d) because `Ensure` preserves the old flag
(`F3.6`). Defer actually *sending* the confirmation code to `R1.1`'s transport — which means B4's
new identifier is unverified and, under `R2.4`'s default-false enforcement, still usable for login
until a tenant opts in. That is coherent with `032a` §8 Q1's answer.

**R3.4 — The A13 action set for `032e`:** `password.change`, `identifier.change`, `mfa.disable`,
`danger.deactivate`, `danger.delete` — added to the set `033` already consults (which covers TOTP
replace and backup-code regenerate). Keep the freshness window as the single primitive (`033`'s
`stepUpFreshness`), because per-action policy would need a tenant-config key that no consumer asks
for yet (priority/scope check: infra-not-required ⇒ slim).

**R3.5 — B4's step-up must come *before* the identifier is read for confirmation**, and the page
must not echo the current identifier back into a URL (D-S3: server-side state, no `next=` echo).

### Open questions (for the design doc / user)

1. **Does changing your login identifier invalidate your current session?** Options: **(A)** no —
   keep the session, offer the ASVS V7.4.3 option (recommended: the user just proved themselves);
   **(B)** yes, force re-login (defensible for a recovery-email change, hostile for a username typo
   fix).
2. **B3: does the *current* session get rotated?** ASVS V7.2.4 implies yes. `033`'s session cookie
   machinery exists; recommended: **rotate the current session id on password change** and revoke
   the others only when the box is ticked.
3. **Is there a tenant-config key for "require step-up on these actions", or is the set fixed?**
   Recommended: **fixed set in v1** — a policy key with exactly one consumer's worth of value is
   speculative configuration (priority/scope check §2).
4. **B2: may a user remove a now-required attribute?** `ValidateBag(bag, existing, input)` already
   receives `existing`, which is what makes partial/merge semantics possible
   (`attributeschema/validate.go:30`); recommended: **re-validate the merged result and reject a
   submission that leaves a required attribute missing**, with the specific field named.

---

## 4. Axis 4 — account lifecycle: B10 danger zone, B8 sessions, B9 connected apps

### Key findings

**F4.1 — The `M1.2` prerequisite is narrower than it sounds: a `deleted` status exists, but no
grace window does.** `directory.users.status` is already
`text NOT NULL DEFAULT 'active' CHECK (status IN ('active','disabled','deleted'))`
(`modules/directory/migrations/000002_directory_data_model.up.sql:13-14`), so the *states* are
there. What is missing is exactly what `spec.md` §7 and `022c` §146–148 itemise: a pending-deletion
state (e.g. `deletion_requested`), a `restore_until` timestamp, and a purge marker — plus the
`D017` grace-length key (default 14 days, fail-closed) and a purge job. `022c` §150 is explicit
that these are "recorded dependencies, not fabricated here".

**F4.2 — Admin deletion today is immediate and has no restore path.** `deleteUser` sets
`deleted := "deleted"` straight into the row (`httpapi/users.go:249-252`) — there is no window in
which a user or an admin could walk it back. So B10's wireframe (`022c` §87: "`restore_until` date
and a Restore action") cannot be satisfied by reusing existing behaviour; it needs the state
transition.

**F4.3 — There is no scheduler in the repository.** A search for `cron`, `scheduler`, `worker` and
`ticker` across `cmd/`, `modules/` and `libs/` finds no job runner. A purge job is therefore a new
mechanism, and per the priority/scope check (infra/ops, not required by this task's *Done when*)
it is a candidate for **defer**, provided the state machine does not become wrong in the meantime.

**F4.4 — B8 and B9 need *no* new read seams; they were explicitly built for these pages.**
`contract.SessionReader` is documented as "the consumption surface for M2.5 pages" with
`ListSessions(ctx, subject) ([]SessionSummary, error)` and `ListGrants(ctx, subject)
([]GrantSummary, error)` (`modules/authn/contract/session.go:45-49`); `SessionSummary` carries a
`Current bool` and `GrantSummary` carries client id/name/scopes/authorized/last-used (`:26-42`).
The implementations exist: `session/store.go:756` (`ListSessions`) and `session/grants.go:16`
(`ListGrants`). `SessionWriter` (`Revoke`, `RevokeAllOthers`, `RevokeGrant`) is implemented with
owner scoping in `opstorage/sessionops.go:19-24`.

**F4.5 — The one genuinely missing B8 wiring is `WithCurrentSessionID`, and `033` already assigned
it to `032e`.** `session/store.go:121-124` defines it, but a search shows it is called **only from
tests** (`store_test.go:80`, `store_integration_test.go:261,294`) — no production call site. `033`
§1.2 records "no `033` reader exists (rule 10); `032e`'s B8 sets it". Without it, `Current` is
always false and the "this device" marker on B8 cannot render.

**F4.6 — Grant revocation is already modelled as a state change, not a row delete.** `authn.grants`
carries `revoked boolean NOT NULL DEFAULT false` plus `revoked_at`, with
`UNIQUE (tenant_id, subject, client_id)` (`modules/authn/migrations/000002_authn_sessions.up.sql:66-81`).
Combined with `F4.4`, B9 is a handler + template over existing operations.

**F4.7 — The GDPR Art. 17 vs append-only-audit conflict is largely already dissolved by Asmita's
audit payload discipline.** Directory audit payloads are documented as "metadata-only (no PII
values)" (`httpapi/support.go:90`), so purging a user's rows does not have to touch audit rows —
the audit keeps opaque entity ids. Guidance consistently recommends anonymising the *user
reference* in an audit log rather than deleting the entry, because deleting it destroys log
integrity, and treats erasure as conditional on Art. 17(3)(b)/(e) exceptions with a one-month
response window (Art. 12(3))
[Source](https://complyjudge.com/en/resources/gdpr-right-to-erasure-article-17-saas-implementation)
(accessed 2026-11-11, confidence: **Low** — single vendor blog; corroborated in direction only by
the [ICO's storage-limitation guidance](https://ico.org.uk/for-organisations/uk-gdpr-guidance-and-resources/data-protection-principles/a-guide-to-the-data-protection-principles/storage-limitation/)
and [ICO right-to-erasure](https://ico.org.uk/for-organisations/uk-gdpr-guidance-and-resources/individual-rights/individual-rights/right-to-erasure)
(accessed 2026-11-11, confidence: Medium, tier: Established). **No legal advice; the retention
decision is the product owner's.**)

### Recommended decisions for Asmita

**R4.1 — B8/B9 are handlers + templates only.** Wire `WithCurrentSessionID` from the `/account`
gate (the session is already resolved there by `033`'s `SessionResolver`), then render
`ListSessions`/`ListGrants` through `libs/ui`'s existing `SessionRow` component
(`libs/ui/components.go:388-393`, already carrying `Current` and `Revoke`) and revoke through the
existing `SessionWriter`. No new contract surface, no new table.

**R4.2 — B10 splits into a part `032e` can own and a part that needs the `M1.2` schema slice.**
Deactivate (`active → disabled`) is **buildable now**: the status value exists, the transition is
reversible, and it needs only a `UserWriter` lifecycle method plus step-up + confirm. Delete needs
the pending-deletion state. Recommended sequencing in the design: **build Deactivate in `032e`, and
present Delete's data slice as an explicit option** (see open question 1) rather than quietly
inventing columns that `spec.md` §7 assigns to `M1.2`.

**R4.3 — Whatever is chosen for Delete, the purge mechanism must not be silently omitted.** A
`deletion_requested` state with an elapsed `restore_until` and no purge leaves the account
suspended forever: no data is erased (GDPR never completes) and the user is locked out. If the job
is deferred, the design must state where the data actually goes — see open question 1 options.

**R4.4 — Erasure must be defined per store, and the audit is explicitly out of scope for
deletion.** Purge removes `users`, `identifiers`, `credentials`, `user_metadata`/`app_metadata`,
sessions and grants; audit rows are retained (metadata-only already, `F4.7`) with the retention
rationale recorded in the design — that is the Art. 17(3)(b)/(e) argument in one line.

### Open questions (for the design doc / user)

1. **How does B10 "Delete" land, given the `M1.2` prerequisite is unmet and there is no scheduler?**
   Options: **(A)** *schema slice + no job*: add `deletion_requested_at`/`restore_until` (idempotent
   migration, rule 11), render the grace window and Restore, and **defer the purge** — honest, but
   erasure never completes while the account sits suspended (**the GDPR hole in this option**);
   **(B)** *schema slice + lazy purge*: purge on a read path (e.g. next login attempt after
   `restore_until`) — no scheduler, erasure does complete, but the purge is opportunistic;
   **(C)** *schema slice + a `system_batch` goroutine in `cmd/asmita`* (recommended if Delete ships
   at all) — a small periodic loop, no new dependency, matches how the outbox relay already runs;
   **(D)** *Deactivate only in `032e`*, Delete deferred to a later milestone with its own design —
   smallest scope, but `spec.md` §5.1 `B-danger` stays unmet and `022c`'s v1 grace-rendering
   decision (user, 2026-10-20) is not honoured.

   **ANSWERED by the user (2026-11-11): Option D — B10 ships Deactivate only; Delete is deferred
   out of `032e` to its own design + milestone.** Rationale: `status='disabled'` already exists
   (`000002_directory_data_model.up.sql:13-14`), the transition is reversible, and it can end live
   sessions with the seams that exist (`SessionWriter.RevokeAllOthers`, `GlobalRevoker`) — so the
   *control* ships now without touching `M1.2` pending-deletion/`restore_until` or the `D017`
   grace-length key/purge job, none of which exist yet and all of which are recorded in
   `spec.md` §7 as unmet prerequisites owned by `M1.2`/`G1`. **Consequences recorded for `032e`
   §8 and the M2.5 re-scope note:** (a) `spec.md` §5.1 `B-danger` stays **unmet** by `032e` —
   M2.5's Done-when evidence must not claim the full danger zone; (b) the `022c` §144–150
   decision (user, 2026-10-20) that v1 *does* render the grace window and Restore is **not
   honoured in v1** — it moves to the deferred Delete design; (c) the `022c` §87 `restore_until`
   date + Restore action are likewise deferred; (d) an explicit `032e` §12 note must record the
   deviation from `022c` so the wireframe's recorded dependency stays traceable. The GDPR hole
   in option (A) is therefore avoided by *not* shipping a half-state at all.
2. **Does Deactivate also end live sessions?** Recommended: **yes** — otherwise a disabled account
   keeps working for the length of its access-token TTL, which defeats the control. The pieces
   exist (`SessionWriter.RevokeAllOthers`, `GlobalRevoker` for refresh/denylist containment per
   `023c`).
3. **Purge scope: hard-delete the row, or tombstone with PII nulled?** Recommended for v1:
   **hard-delete user-scoped PII rows and keep the `users` row as a tombstone with nulled columns**
   if any FK/reference requires it — otherwise hard delete. This needs one look at the FK graph at
   design time and is an implementation-note, not an open product question.
4. **Should the grace length be a `D017` tenant-config key *in this slice*?** Recommended: **yes,
   register `account.deletion_grace` default 14 days, fail-closed** — it is required for
   `restore_until` to be computable at all, so it is not optional infra, it is part of the feature
   (contrast the purge job, which is).

---

## Key Findings

The five insights that should drive the `032e` design. **First, the delivery channel is the real
blocker, not recovery itself.** Every part of a safe recovery flow — uniform copy, uniform timing,
single-use HMAC'd codes, per-identifier rate limits, no account mutation before the code is
presented — is implementable in Asmita today; only the *transport* is missing, and NIST SP
800-63B-4 §4.2.3 makes the notification a SHALL ("In all cases, account recovery SHALL cause a
notification to be sent"), which a log sink does not satisfy. Both references solve this the same
way: separate issuance from transport behind a one-method interface, with a real transport opt-in
and a log/file sink as the always-present default (zitadel's `debugChannels`,
`.refs/zitadel/internal/notification/senders/debug.go:11-31`; kratos's `courier.Channel`,
`.refs/kratos/courier/channel.go:10-13`). **Second, `UserWriter.Create` should not be written
from scratch** — `createUser` already runs the whole one-transaction sequence
(user → identifiers → credentials → both bags → outbox → audit, `httpapi/users.go:23-99`), so the
design's job is to *extract* a shared internal spine and expose a self-service variant that
structurally omits `app_metadata`, not to duplicate the logic. **Third, the compiled schema struct
cannot cross the module boundary** — `attributeschema.Attr.Rules` embeds a `*regexp.Regexp`
(`types.go:84-97`) — so the seam must be a rendering *projection* plus a directory-side `Validate`;
this sharpens research R4.4's `[]byte` sketch into something implementable without weakening M1.3's
"schema is the only authority". **Fourth, B2 does not need M3.4.** The M1.3 schema already
determines who may read and write each attribute (`WritableBy` defaults to admin, `ReadableBy`
defaults to `WritableBy`, `types.go:41-43`), which is sufficient authority for a correct profile
page; M3.4 adds an authorization layer on top later. **Fifth, B8/B9 are already built.**
`contract.SessionReader` is literally documented as "the consumption surface for M2.5 pages"
(`session.go:45`) with `ListSessions`/`ListGrants` implemented, and `SessionWriter` with owner
scoping exists — the only hole is `WithCurrentSessionID`, which is defined (`session/store.go:121`)
but called from tests only, exactly as `033` §1.2 recorded.

## Strategic Recommendations

1. **Ship the `Notification` seam with a log-sink default, and scope SMTP to a follow-on** — it
   unblocks A11/A12's whole logic without a new dependency or an env secret, and matches both
   references' posture. Evidence: `.refs/zitadel/internal/notification/senders/debug.go:11-31`,
   `.refs/kratos/courier/channel.go:10-13`.
2. **Extract one shared create/update spine inside `modules/directory` and hang both the admin
   HTTP handler and the new `contract.UserWriter` off it** — this is the difference between a
   self-service path that stays consistent with the admin path and two implementations that drift.
   Evidence: `httpapi/users.go:23-99`, STRUCTURE rules 2/3/6.
3. **Define `AttributeSchema.Fields` as a projection and `AttributeSchema.Validate` as the only
   authority, both directory-side** — render what the form needs, validate where the compiler
   lives. Evidence: `attributeschema/types.go:84-120`, `httpapi/attrs.go:20-55`, research R4.4.
4. **Build B2 from the schema's own `writable_by`/`readable_by` fields and defer M3.4 unchanged** —
   removes a false dependency and keeps the M2.5 scope inside M2. Evidence:
   `attributeschema/types.go:41-43`.
5. **Treat B10 as two decisions, not one** — Deactivate ships (status value exists, `000002:13-14`),
   while Delete's pending-deletion state, grace key and purge mechanism are presented as explicit
   options, because `spec.md` §7 assigns them to `M1.2`/`D017` and no scheduler exists in the repo.
   Evidence: `000002_directory_data_model.up.sql:13-14`, `022c` §146–150.

## Risks and Uncertainties

- **The sub-agent fan-out did not run** (provider free-usage limit, same as the `033` critic
  session), so this report is in-session research rather than multi-agent triangulation. Confidence
  is high for everything read directly from `.refs/` or the repo (`file:line`-backed), and reduced
  for the standards layer where only a few pages were fetched.
- **The GDPR/audit-retention guidance is the weakest-sourced part of this report**: the specific
  "anonymise rather than delete audit entries" recommendation rests on vendor blogs (confidence:
  Low); the ICO sources corroborate the retention-logic direction only (Medium). No legal advice.
- **`ASVS V6.3.8`** was cited for uniform recovery responses by a secondary source only; the OWASP
  Forgot Password cheat sheet carries the same requirement and is cited instead. Not independently
  verified against the ASVS 5.0 PDF.
- **Open question 3 in Axis 2** (duplicate-email on registration) has a real tension between
  enumeration safety and UX that research cannot settle — it is a product call.
- **B10 option (A)** has a genuine GDPR hole (erasure never completes) that must be surfaced to the
  user, not buried in a design doc.
- **No evidence gathered on `021b`'s attribute-collection *content* for a specific tenant** — the
  design should render whatever the active schema declares rather than assume fields.

## Next Steps

- Present the four axes' open questions to the user one at a time with recommended answers
  (AGENTS.md: one question, recommended option, codebase-first evidence) — starting with Axis 1's
  "does `032e` ship A11/A12 without a transport?", which gates the slice's shape.
- Draft `docs/designs/M2-authentication/032e-registration-selfservice.md` with the why-preamble,
  per-decision option sets (≥2 alternatives each), package/file layout, verbatim idempotent DDL,
  test plan, verify commands and the sibling HTML companion.
- Self-grill with `design-grill` (answers 1–17 + §2b failure-mode probes), then the independent
  `design-critic`, then present both verdicts for user approval. No code before `Status:
  APPROVED`.
- Decide whether `032e` should be **split into sub-designs** before grilling (AGENTS.md
  2026-10-16 directive): registration/attribute-collection seams vs recovery vs self-service pages
  vs danger-zone data slice are four bounded concerns with independent approval points, and the
  danger-zone data slice in particular touches `M1.2`/`D017` territory.

---

## Sources

| Source | What it supports | Tier |
| --- | --- | --- |
| `.refs/kratos/courier/channel.go:10-13`, `courier.go:75`, `message.go:171-187`, `courier/stub/` | F1.2 — one-method delivery interface + async queue + stub impl | Primary |
| `.refs/zitadel/internal/notification/senders/debug.go:11-31`, `email.go:34-56`, `chain.go` | F1.3 — always-on log/fs sink, transport opt-in | Primary |
| `.refs/kratos/selfservice/strategy/code/code_recovery.go:34-63,70-140` | F1.4 — HMAC, one-time, expiry, admin/self-service type | Primary |
| `.refs/kratos/driver/config/config.go:1374-1391`, `embedx/config.schema.json` | F1.5 — 1h default lifespans, `notify_unknown_recipients=false` | Primary |
| `.refs/kratos/selfservice/strategy/code/code_sender.go:226,253` | F1.3 — unknown-recipient notification gated behind an opt-in | Primary |
| `.refs/kratos/selfservice/strategy/password/registration.go:99-106,121` | F2.2 — server-side schema resolution + structured field errors | Primary |
| `.refs/kratos/identity/identity.go:106,111,131,134`; `extension_verification_test.go:53-97` | F3.1, F3.6 — traits/public/admin split; address returns to pending | Primary |
| [NIST SP 800-63B-4 §4 Events](https://pages.nist.gov/800-63-4/sp800-63b/events/) | F1.1, F1.5, F1.7, F1.8 — recovery notification SHALL; 24h email code; ≥6 digits; recovery vs binding | Primary |
| [NIST SP 800-63B-4 PDF](https://nvlpubs.nist.gov/nistpubs/SpecialPublications/NIST.SP.800-63B-4.pdf) | §4.2.3 account recovery notification, §4.6 account notifications | Primary |
| [OWASP ASVS 5.0.0 PDF](https://raw.githubusercontent.com/OWASP/ASVS/v5.0.0/5.0/OWASP_Application_Security_Verification_Standard_5.0.0_en.pdf) | F1.7, F3.3 — V6.2.1–V6.2.12, V6.4.3, V6.4.6, V7.4.3, V7.2.4 | Primary |
| [OWASP Forgot Password Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Forgot_Password_Cheat_Sheet.html) | F1.6 — uniform message/time, side channel, single use, no lockout | Established |
| [OWASP Authentication Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html) | F3.3 — current-password verification rationale; generic error responses | Established |
| [OWASP WSTG IDNT-04](https://owasp.org/www-project-web-security-testing-guide/stable/4-Web_Application_Security_Testing/03-Identity_Management_Testing/04-Testing_for_Account_Enumeration_and_Guessable_User_Account) | F1.6 — timing side-channel on reset emails | Established |
| [ICO storage limitation](https://ico.org.uk/for-organisations/uk-gdpr-guidance-and-resources/data-protection-principles/a-guide-to-the-data-protection-principles/storage-limitation/) · [ICO right to erasure](https://ico.org.uk/for-organisations/uk-gdpr-guidance-and-resources/individual-rights/individual-rights/right-to-erasure) | F4.7 — retention must be justified; erasure scope | Established |
| Vendor SaaS-GDPR guides (complyjudge, secureSlate) | F4.7 — anonymise-not-delete for audit rows (**Low** — flagged) | Low |
| `modules/directory/internal/attributeschema/types.go:41-45,84-120`, `validate.go:30` | F2.3, F3.2 — compiled schema shape, `*regexp.Regexp`, principal defaults | Primary (repo) |
| `modules/directory/internal/httpapi/attrs.go:20-55`, `users.go:23-99,249-252`, `support.go:91-157` | F2.4, F2.5, F4.2 — validate/merge, one-tx create, immediate delete, error mapping | Primary (repo) |
| `modules/directory/contract/{dto,credentials}.go`, `internal/credentials/store.go:58`, `internal/passwordpolicy/policy.go` | F2.6, F2.7, F3.4 — AppMetadata in DTO, policy at set-time, `VerifyPasswordForSubject` | Primary (repo) |
| `modules/directory/internal/identifiers/store.go:35,68,73,117-119` | F2.8, F3.6 — `verified` is an explicit insert argument, preserved on re-Ensure | Primary (repo) |
| `modules/authn/internal/flows/{handler.go:131-167,interfaces.go:17-19,111-151}` | F2.1, F1.1 — the stubs, the unimplemented seam, `Deps` | Primary (repo) |
| `modules/authn/contract/{session,credentials}.go`, `internal/session/{store.go:121,756,grants.go:16}`, `internal/opstorage/sessionops.go` | F3.3, F3.4, F4.4, F4.5, F4.6 — read/write seams exist; `WithCurrentSessionID` test-only | Primary (repo) |
| `modules/directory/migrations/000002_directory_data_model.up.sql:13-14` | F4.1 — status CHECK already includes `deleted` | Primary (repo) |
| `libs/ui/components.go:388-407` | F2.9, R4.1 — `SessionRow`, `AttributeList` exist; no schema-driven form component | Primary (repo) |
| `docs/designs/UX-design/{021b,021c,022c}.md`, `spec.md` §5.1/§7, `022c` §144-150 | F4.1 — recorded `M1.2`/`D017` prerequisites; A13 moments assigned to `032e` | Primary (docs) |
