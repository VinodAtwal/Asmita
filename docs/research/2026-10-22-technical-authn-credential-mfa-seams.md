# Technical research — authn credential verification, MFA seams, and the login step machine

- **Date**: 2026-10-22
- **Scope**: design inputs for the reopened **M2.4 (TOTP MFA)** + **M2.5 (registration / login /
  account flows)**, re-scoped as slices S1–S4 (see `MILESTONES.md` M2.4/M2.5 reopen note).
- **Style**: follows `2026-10-08-technical-credentials-identifiers.md` — every non-obvious claim
  cites a local `file:line` (repo or the pinned upstream clones in `.refs/`) or a URL.
- **Standing decisions this report does NOT re-open** (user, 2026-10-22): the **directory owns
  credentials + identifiers** (two new `directory/contract` seams); the **TOTP secret stays in
  `authn.totp_secrets`** (an authN factor, not identity data).
- **Local upstream references**: `.refs/zitadel`, `.refs/keycloak`, `.refs/kratos` (plus `.refs/fosite`,
  `.refs/keto` — not central here).

---

## 1. Axis 1 — password verification across a module boundary

### Key findings

**F1.1 — All three references keep verification behind a provider/command seam, never a raw store
read from the UI layer.**

- **zitadel**: the login console never reads a password store. It calls a *command*:
  `Commands.HumanCheckPassword(ctx, orgID, userID, password, authRequest)`
  (`.refs/zitadel/internal/command/user_human_password.go:359-360`), which first loads the org
  login policy (`getOrgLoginPolicy`, line 371) and refuses if
  `!loginPolicy.AllowUsernamePassword` (lines 376-380), then runs `checkPassword(...)` with a
  `tarpit` callback (line 384). The session variant does the same
  (`.refs/zitadel/internal/command/session.go:77-80`).
- **keycloak**: the credential is validated through an SPI —
  `org.keycloak.credential.CredentialProvider` / `CredentialInputValidator` /
  `CredentialInput` (`.refs/keycloak/server-spi/src/main/java/org/keycloak/credential/`).
  The login console hands a `CredentialInput` to the provider; it never touches the credential
  table.
- **kratos**: the strategy resolves the identity *by credential identifier* and then compares:
  `FindByCredentialsIdentity` + hasher compare in
  `.refs/kratos/selfservice/strategy/password/login.go:120-131` (the `Strategy.Login` entry is
  line 51).

**F1.2 — The "user not found" vs "wrong password" distinction is deliberately handled at the
seam/UI layer, not by exposing two public outcomes.**

- **kratos is the strictest and the best model for Asmita**: an unknown identifier and a wrong
  password produce the **same** error value and are **timing-equalized**:
  - unknown identifier → `time.Sleep(x.RandomDelay(hasher.ExpectedDuration, hasher.ExpectedDeviation))`
    then `schema.NewInvalidCredentialsError()`
    (`.refs/kratos/selfservice/strategy/password/login.go:79-81`);
  - wrong password → the **same** `NewInvalidCredentialsError()`
    (`.refs/kratos/selfservice/strategy/password/login.go:111`).
  - `RandomDelay` is a bounded normal distribution around the hasher's expected duration
    (`.refs/kratos/x/time.go:35-42`) — i.e. timing noise is shaped to the argon2 cost, not a flat
    sleep.
- **zitadel** makes it *policy-driven*: `LoginPolicy.IgnoreUnknownUsernames`
  (`.refs/zitadel/internal/repository/policy/login.go:27`) decides whether an unknown username is
  treated as "not found" or as a password failure; the auth-request layer branches on it to
  decide whether to swallow `ErrUserNotFound` (`.refs/zitadel/internal/auth/repository/eventsourcing/eventstore/auth_request.go:400`)
  or `command.ErrPasswordInvalid` (line 404), and applies the tarpit when false
  (line 833).
- **zitadel's anti-automation is a tarpit, not just a uniform response**: after
  `MinFailedAttempts`, each `StepSize` more failures adds `StepDuration`, capped at `MaxDuration`
  (`.refs/zitadel/internal/config/systemdefaults/tarpit.go:20-34`), and it is wired as
  `repo.tarpit` (`.refs/zitadel/internal/command/command.go:252`). It is applied on the
  *unknown-username* path specifically via `loginPolicy.IgnoreUnknownUsernames == false`
  (`.refs/zitadel/internal/command/user_human_password.go:380-384`).

**F1.3 — zitadel's policy gates verification *before* the hash comparison.** `AllowUsernamePassword`
and `IgnoreUnknownUsernames` are both `LoginPolicy` fields
(`.refs/zitadel/internal/repository/policy/login.go:24-27`), i.e. per-org, resolved once per
attempt, not per-request config.

### Recommended decisions for Asmita

**R1.1 — The seam is a single narrow directory contract method that resolves AND verifies, so the
two-call split cannot be misused.** Given the user decision (directory owns both), declare in
`modules/directory/contract`:

```go
// CredentialVerifier is the directory-owned password check (M2.5 S1).
// A nil Err is only "the password matched" — it never reports whether the
// identifier existed; callers treat every non-nil error as one uniform
// "invalid credentials" outcome (authn keeps the response shape).
type CredentialVerifier interface {
    // Verify resolves identifier (email | username | phone, raw user input) to a
    // directory user within tenant and compares the password. It returns the
    // resolved subject on success (for SetAuthRequestAuthorized) and a uniform
    // error on any failure. The implementation owns identifier normalization,
    // the argon2 compare, and the equalization delay.
    Verify(ctx context.Context, tenant tenancy.Tenant, identifier, password string) (subject string, err error)
}
```

*Rationale*: (a) kratos's two-step (`FindByCredentialsIdentity` then compare) works because both
steps live in one package; splitting normalization into `IdentifierResolver` and the compare into a
second interface forces authn to sequence them — which is exactly where the enumeration and timing
oracles re-enter. (b) The directory already has the normalized identifier lookup
(`modules/directory/internal/identifiers/store.go` `Lookup`) *and* the PHC hash compare
(`modules/directory/internal/credentials/store.go:95` `Verify`) in one module; the seam collapses
what is already one unit of work. (c) It mirrors zitadel's `HumanCheckPassword` one-command shape
(`user_human_password.go:360`).

**`IdentifierResolver` still exists as the second seam, but only for non-password flows** — the A1
identifier step's "does this identifier route to password / passkey / federated?" decision and the
registration "is this identifier taken?" check. It must NOT return existence answers to a
pre-password query on the login path. Signature:

```go
type IdentifierResolver interface {
    // Route classifies a raw login identifier for A1 routing.
    // It returns only the credential *methods* available (password / passkey /
    // federated) — never "user exists" as a standalone answer.
    Route(ctx context.Context, tenant tenancy.Tenant, identifier string) (methods []string, err error)
}
```

*Alternative considered and rejected* (recorded so the option set exists): a two-interface split
(`IdentifierResolver.Lookup` + `CredentialVerifier.Verify(subject, password)`). It reads symmetric
with `directory/contract.UserResolver` (added for M2.6) but puts the uniform-response and
equalization burden on every caller — rejected for F1.2.

**R1.2 — The equalization delay lives in the DIRECTORY implementation, not in authn.** The seam
returns only after the delay has been applied for the unknown-identifier case, using the same
shape as kratos (`RandomDelay` around the hasher's expected duration,
`.refs/kratos/x/time.go:35-42`): on identifier-not-found, run one **dummy argon2 verify** against a
fixed decoy hash *and* sleep the same distribution, then return the same error. Because authn only
sees one error value, it cannot accidentally leak the branch.

*Alternative considered*: authn applies the delay (it owns the HTTP response). Rejected — authn
would need to know *which* branch happened to decide whether to delay, and that knowledge is the
oracle itself.

**R1.3 — The seam reports failed-attempt signals, not error taxonomy.** To let authn rate-limit
(and later lock out) without learning user existence, `Verify` returns
`err` only; the *directory* owns the attempt counter for a known subject, and authn owns a
per-tenant + per-identifier (hash of identifier, not plaintext) rate limit at the HTTP layer.
zitadel's tarpit config (`.refs/zitadel/internal/config/systemdefaults/tarpit.go:20-34`) is the
reference shape for the delay ramp; Asmita's first cut ships the equalization delay + HTTP rate
limit only — lockout policy is a later, separately designed key.

**R1.4 — authn's flows handler receives `CredentialVerifier` (and `IdentifierResolver`) through
`flows.Deps`**, exactly like `flows.Deps.AttrSchema` was already shaped to do
(`modules/authn/internal/flows/interfaces.go:16-17`), and `cmd/asmita` wires the directory
implementation — the same wiring pattern the M2.6 subject resolver injection used.

---

## 2. Axis 2 — MFA (TOTP + backup codes) policy and challenge

### Key findings

**F2.1 — zitadel decides required-vs-optional at the org login policy, with two separate
"force" flags and re-check lifetimes.**

- `LoginPolicy.ForceMFA` and `ForceMFALocalOnly`
  (`.refs/zitadel/internal/repository/policy/login.go:24-25`) — the per-org required toggle;
- `SecondFactorCheckLifetime` / `MultiFactorCheckLifetime` (lines 36-37) — how long a satisfied
  MFA check stays valid, i.e. the "don't re-prompt within N" window;
- the auth-request layer copies them into the request
  (`.refs/zitadel/internal/auth/repository/eventsourcing/eventstore/auth_request.go:418`
  (`MaxOTPAttempts`), `:988` (`ForceMFA`));
- the possible-step machine includes `MFAPromptStep` and `MFAVerificationStep`
  (`.refs/zitadel/internal/domain/next_step.go:149,158`).

**F2.2 — zitadel encrypts the TOTP secret at rest with a dedicated MFA encryption key; recovery
codes are hashed with the password hasher.**

- TOTP secret: `crypto.Encrypt([]byte(key), c.multifactors.OTP.CryptoMFA)`
  (`.refs/zitadel/internal/command/user_human_otp.go:25` and `:116`) — a `CryptoMFA` key distinct
  from the primary crypto key;
- recovery codes: `domain.HashRecoveryCodesIfNeeded(ctx, codes, c.userPasswordHasher)`
  (`.refs/zitadel/internal/command/user_human_recovery_codes.go:37`) and generation at `:81`;
  verification via `ValidateRecoveryCode` against the hasher (`:172`).

**F2.3 — keycloak models OTP parameters as a realm-level policy and single-use codes as an explicit
flag.**

- `OTPPolicy` carries type/algorithm/initialCounter/digits/lookAheadWindow/period
  (`.refs/keycloak/server-spi/src/main/java/org/keycloak/models/OTPPolicy.java:38,61`);
  defaults = TOTP + HMAC-SHA1 + 6 digits + window 1 + period 30 (line 75), and
  `DEFAULT_IS_REUSABLE = false` (line 76) — **replayable OTP codes are opt-in, off by default**;
- TOTP setup is a **required action** — `UpdateTotp implements RequiredActionProvider,
  RequiredActionFactory, CredentialRegistrator`
  (`.refs/keycloak/services/src/main/java/org/keycloak/authentication/requiredactions/UpdateTotp.java:72`),
  with an `add-recovery-codes` config property that forces recovery-code setup *after* OTP
  (lines 75-92);
- recovery codes are their own required action (`RecoveryAuthnCodesAction.java` in the same dir).

**F2.4 — kratos has NO TOTP.** Its second-factor credential types are only
`lookup_secret` and `webauthn` (`.refs/kratos/identity/credentials.go:94-95`, both listed as the
multi-factor set at `:138-140`). **Asmita must not look to kratos for TOTP design** — it is the
reference for *flow shape* (Axis 1/3) and for passkeys (already consumed in M2.3), not for OTP.

### Recommended decisions for Asmita

**R2.1 — Register three `mfa.*` policies in `libs/tenantconfig` from the authn module, mirroring
how `token.RegisterConfig` and the webauthn policy already register**
(`modules/authn/internal/token/policy.go:149-151`, `modules/authn/internal/webauthn/policy.go:26-35`):

| Key | Type | Default | Notes |
| --- | --- | --- | --- |
| `mfa.required` | `off` \| `required` | `off` | the per-tenant off/required toggle M2.4's *Done when* names; `off` = challenge never blocks login, `required` = A4 challenge is mandatory for password logins |
| `mfa.totp.enabled` | bool | `true` | whether TOTP enrolment/challenge is offered at all |
| `mfa.totp.issuer` | string | tenant display name | what the authenticator app shows (RFC 6238 otpauth:// issuer) |
| `mfa.totp.digits` | int (6\|7\|8) | `6` | keycloak's `OTPPolicy` digits |
| `mfa.totp.period` | int (15\|30\|60) | `30` | keycloak's `OTPPolicy` period (`.refs/keycloak/.../OTPPolicy.java:75`) |
| `mfa.totp.window` | int (1..10) | `1` | keycloak's lookAheadWindow — clock-drift tolerance |
| `mfa.backup_codes.count` | int (0..20) | `10` | number issued at enrolment |
| `mfa.remember_seconds` | int | `0` | zitadel's `SecondFactorCheckLifetime` analogue (`.refs/zitadel/.../policy/login.go:36`); `0` = never remember, always challenge |

*Why a flat `mfa.required` + feature sub-keys* rather than zitadel's `ForceMFA` +
`ForceMFALocalOnly`: Asmita has no "local vs federated" MFA split yet (SAML/OIDC logins set their
own AAL — M2.6 already decides AAL from a recognised MFA context), so a second flag would be
speculative (STRUCTURE rule 10). `mfa.remember_seconds` covers the lifetime concept with one key.

**R2.2 — The TOTP secret is sealed with the existing authn master key, reusing the keystore's
AES-GCM helper rather than introducing a crypto library.** `keystore` already has
`MasterKey [32]byte`, `seal(master, plain)`, `newGCM(master)`, `DecryptPrivate(master, sealedB64)`
(`modules/authn/internal/keystore/keystore.go:62,303,315,287`). The existing `000004` column
`secret_encrypted text` matches this (base64 sealed blob) — keep the column, document the key.

*Alternative*: a dedicated `mfa` encryption key (zitadel's `CryptoMFA`, F2.2). Rejected for now —
Asmita has exactly one master key today and a second key means a second env var + rotation path
for a factor not yet in production (STRUCTURE rule 6 / minimal code). Recorded as a follow-up if
key-separation is ever required.

**R2.3 — Backup codes are HASHED, never encrypted or stored plaintext** (zitadel
`user_human_recovery_codes.go:37,81`): store with the same argon2 PHC hasher the directory uses for
passwords (via `libs/spi.Hasher` — already the SPI seam, `libs/spi/hasher.go:12`), single-use
enforced by the `used_at IS NULL` partial-index lookup the store already implements
(`modules/authn/internal/mfa/postgres.go:103-104`).

**R2.4 — The MFA challenge is a step in the existing machine, not a separate flow.** zitadel keeps
`MFAPromptStep`/`MFAVerificationStep` inside the auth request's possible-step list
(`next_step.go:149,158`, chosen by `renderer.go:283-299`). Asmita's A4 page therefore reads and
writes the same request-scoped state as A1/A2/A5 (Axis 3, R3.x) with `amr` gaining `"otp"` and
`aal` rising to 2 — the columns already exist (`000001_authn_op.up.sql:51-53`
`amr/acr/auth_time`), and `SetAuthRequestAuthorized` already carries `amr, acr, aal, authTime`
(`modules/authn/internal/webauthn/handler.go:25-26`).

**R2.5 — Enrolment (A9/A10) is driven by policy like keycloak's required action:** when
`mfa.required = required` and the subject has no verified TOTP secret, the post-auth step machine
interposes A9 (enrol) → A10 (backup codes) before the consent/callback step — the same
"required action before continuing" ordering as `UpdateTotp` (F2.3).

---

## 3. Axis 3 — the auth step machine (A1 → A2 → A4 → A5) and its state

### Key findings

**F3.1 — zitadel persists the ENTIRE auth request (all step state) as one JSONB row keyed by id.**

```sql
CREATE TABLE auth.auth_requests (
    id TEXT NOT NULL,
    request JSONB NULL,
    code TEXT NULL,
    request_type INT2 NULL, ...
    PRIMARY KEY (id, instance_id)
);
CREATE INDEX auth_code_idx ON auth.auth_requests (code);
```
(`.refs/zitadel/cmd/setup/01_sql/auth.sql:217-229`)

The step list is *derived*, not stored: `AuthRequest.PossibleSteps []NextStep` is computed
(`.refs/zitadel/internal/domain/auth_request.go:48`, tagged `json:"-"`) and re-fetched on every
render (`renderer.go:259`), then walked in order (`renderer.go:268,283-299`).

**F3.2 — kratos persists a typed row per flow with an explicit lifetime and a stored request URL.**
`selfservice_flows_login` columns map 1:1 to `login.Flow` fields: `id`, `nid` (network/tenant),
`expires_at`, `issued_at`, `request_url`, `active_method`, `ui` (JSON), `csrf_token`,
`requested_aal`, `internal_context` (JSON) (`.refs/kratos/selfservice/flow/login/flow.go:49-132`).
The flow is deleted on completion (`.refs/kratos/persistence/sql/persister_login.go:76`).

**F3.3 — The return URL is validated against an allowlist, and is deliberately NOT persisted as a
raw field.** kratos's `ReturnTo` is `db:"-"` (`.refs/kratos/selfservice/flow/login/flow.go:91`) and
is resolved through `SecureRedirectAllowURLs(conf.SelfServiceBrowserAllowedReturnToDomains(...))`
(`flow.go:202-204`) — i.e. the *destination is checked against configured allowed domains at
redirect time*, so even a tampered value cannot open-redirect.

**F3.4 — zitadel's "next" logic is a pure function of stored state + error**, so re-entering a step
is trivial: `renderNextStep` re-fetches by `authReq.ID` + `AgentID` (`renderer.go:259`) and
`chooseNextStep` switches on the step type, passing the current error
(`renderer.go:283-299`) — a failed A2 POST re-renders A2 with the error, no state rewind.

### Recommended decisions for Asmita

**R3.1 — Step state lives as added columns on `authn.auth_requests` (not a new table, not a
cookie).** Rationale: the request row already carries `id`, `client_id`, `subject`, `scopes`,
`response_type`, `redirect_uri`, `state`, `nonce`, `code_challenge`, `prompt`, `max_age`, `amr`,
`acr`, `auth_time`, `done`, `created_at`, `expires_at`
(`modules/authn/migrations/000001_authn_op.up.sql:36-57`); SAML already extended the same table
for correlation rather than adding one (`000006_saml_tracking.up.sql`). A new table would need its
own RLS/policy/grant/index suite (STRUCTURE rules 8/11) for data that has exactly one parent row
and the same lifetime; a cookie cannot hold server-side-only state (pending identifier, chosen
method, TOTP enrolment progress) without becoming forgeable.

Additive columns (one idempotent migration, `ALTER TABLE ... ADD COLUMN IF NOT EXISTS`):

| Column | Type | Purpose |
| --- | --- | --- |
| `step` | `text NOT NULL DEFAULT 'identifier'` | current step: `identifier`,`credential`,`mfa`,`consent`,`enrol_totp`,`enrol_codes`,`attributes`,`done` |
| `identifier_hash` | `text` | sha256 of the submitted identifier — lets A2/A1 render "not you?" without storing the raw identifier in a queryable column |
| `method` | `text` | chosen method for A2: `password`,`passkey`,`federated` |
| `mfa_satisfied` | `boolean NOT NULL DEFAULT false` | A4 completion (feeds AAL2 decision) |
| `attempts` | `integer NOT NULL DEFAULT 0` | per-request step attempts (the HTTP rate-limit is separate) |
| `last_error_code` | `text` | machine-readable error to re-render (never the raw message) |

**R3.2 — The destination is the existing `redirect_uri` column, never an echoed `next=`.** The UX
set requires a stored destination (`021` §3/§4); `auth_requests.redirect_uri` is already validated
against the registered client redirect URIs before the request reaches login
(`modules/authn/internal/opstorage/authrequest.go:88-90`). The flows layer therefore never
accepts a redirect target from the form — it re-reads `redirect_uri` from the row after
`SetAuthRequestAuthorized`, which also closes the open-redirect class (mirrors kratos's
allowlist-at-redirect-time posture, F3.3, but even stricter because the allowlist is the OAuth
client registration).

**R3.3 — PRG is enforced at the handler level: every POST that changes `step` returns `303` to the
step's own GET URL** (`/t/{tenant}/login?authRequestID=...` — the shape the engine already
redirects to, `modules/authn/internal/issuer/issuer.go:103`). Re-entry re-fetches the row by id
(zitadel's `AuthRequestByID` pattern, F3.4) and `chooseStep` re-renders with the stored
`last_error_code`.

**R3.4 — Lifetime inherits `auth_requests.expires_at`** (already set at creation) — no second
expiry to manage. Session fixation: `done` flips true exactly once (already constrained by the
existing row semantics), and the A5 consent outcome writes through the same
`SetAuthRequestAuthorized` path the stub and the webauthn/SAML handlers already use
(`modules/authn/internal/webauthn/handler.go:25-26`).

**R3.5 — `identifier_hash` (not plaintext) is the only identifier form persisted**, so a leaked
`auth_requests` row cannot be mined for attempted usernames (PII boundary, feeds M2.7).

*Alternative considered*: a signed/encrypted cookie holding step state. Rejected — the machine
must survive server restarts and be revocable server-side (a wrong password must invalidate the
pending attempt), and cookie state cannot be revoked.

---

## 4. Axis 4 — MFA + attribute collection against the per-tenant schema; data-model fixes

### Key findings

**F4.1 — References model "must complete MFA before continuing" as a policy-driven required
action/step, not as a hard-coded redirect.** zitadel: `ForceMFA` from the org policy
(`auth_request.go:988`) placed into `PossibleSteps` as `MFAPromptStep`
(`next_step.go:149`); keycloak: `UpdateTotp` as a `RequiredActionProvider` registered on the realm
(`UpdateTotp.java:72`).

**F4.2 — Server-side attribute validation runs against a schema the server loads — the client
never supplies it.** kratos loads the identity schema server-side and decodes/validates the
submission against it (`f.IdentitySchema.URL(ctx, ...)` then `s.decode(&p, r, ds)`
(`.refs/kratos/selfservice/strategy/password/registration.go:99-106`)); required-field violations
are reported as structured node errors (`schema.NewRequiredError("#/password", "password")`,
line 121) — errors are per-field *rule* messages, which is exactly Asmita's
`attributeschema.ValidateBag` shape (rule + message, `modules/directory/internal/attributeschema/validate.go:30,104`).
Field-existence disclosure on registration is inherent (the form shows the fields); the oracle
that matters is on **login**, where no schema-driven field errors exist.

**F4.3 — `000004_mfa.up.sql` defects, verified against the repo:**

| # | Defect | Evidence | Convention violated |
| --- | --- | --- | --- |
| D1 | `tenant_id uuid` on both tables | `modules/authn/migrations/000004_mfa.up.sql` | every other authn table uses `text NOT NULL CHECK (tenant_id <> '')` (`000001:11`, `000002:5`, `000003:18`) |
| D2 | no `region` column | same | STRUCTURE §2 rule 8: every store carries `tenant_id` + `region` (`docs/STRUCTURE.md:80-82`); `000003:19` |
| D3 | **no RLS at all** — `ENABLE`/`FORCE` absent | `pg_class` shows `relrowsecurity = f` for both | `000003` enables + forces RLS via the DO block (`000003:96-99`) |
| D4 | no tenant policy | — | `000003:99` `CREATE POLICY %I ... USING (tenant_id = current_setting('app.tenant_id', true)) WITH CHECK (...)` |
| D5 | **no grants** — `tenant_app`/`system_batch` have zero privileges | `information_schema.role_table_grants` empty for both | `000003:104-111` |
| D6 | no `IF NOT EXISTS` — zero occurrences; the only authn migration with none | grep over `modules/authn/migrations/*.up.sql` | STRUCTURE rule 11 (`docs/STRUCTURE.md:87-91`) |
| D7 | no unique/index discipline for the invariants | only `idx_backup_codes_user` (non-unique, no `IF NOT EXISTS`) | partial unique index needed for one verified TOTP secret per subject |
| D8 | no down/up symmetry statement | `000004.down.sql` drops both tables with `IF EXISTS` (fine) but the up shape is not idempotent, so down→up→up replay breaks at the second `up` if state diverges | rule 11 |

**F4.4 — `internal/mfa` is a dead package**: `grep -rn "internal/mfa"` outside the package returns
nothing; `mfa.FromEffective` hardcodes `Policy{Required: false}`; no `mfa.*` key exists in the
tenantconfig registry (only `mfa.passkey.uv`, `modules/authn/internal/webauthn/policy.go:26`).

### Recommended decisions for Asmita

**R4.1 — Replace `000004_mfa.up.sql`'s contents (same version number, rewritten before M2.4 ships)
with a corrected, idempotent DDL in the exact `000003` style:**

```sql
-- M2.4: TOTP MFA and backup codes (corrected: text tenant_id + region + FORCE RLS + grants + idempotent)
DROP TABLE IF EXISTS authn.backup_codes;
DROP TABLE IF EXISTS authn.totp_secrets;   -- drop-then-create (rule 11: objects w/o CREATE OR REPLACE)

CREATE TABLE IF NOT EXISTS authn.totp_secrets (
  tenant_id     text NOT NULL CHECK (tenant_id <> ''),
  region        text NOT NULL,
  user_id       text NOT NULL CHECK (user_id <> ''),   -- directory subject (opaque), ADR 002 composite-FK parent exposes (tenant_id, id) — no cross-schema FK (rule 2)
  secret_encrypted text NOT NULL,                      -- keystore AES-GCM seal (R2.2); plaintext never stored
  verified_at   timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, user_id)
);

CREATE TABLE IF NOT EXISTS authn.backup_codes (
  id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id text NOT NULL CHECK (tenant_id <> ''),
  region    text NOT NULL,
  user_id   text NOT NULL CHECK (user_id <> ''),
  code_hash text NOT NULL,                             -- argon2 PHC (R2.3)
  used_at   timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);

-- invariants / lookups (all idempotent)
CREATE UNIQUE INDEX IF NOT EXISTS ux_totp_secrets_verified
  ON authn.totp_secrets (tenant_id, user_id) WHERE verified_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_backup_codes_active
  ON authn.backup_codes (tenant_id, user_id) WHERE used_at IS NULL;

-- RLS (matches 000003's DO-block style)
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['totp_secrets','backup_codes'] LOOP
    EXECUTE format('ALTER TABLE authn.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE authn.%I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON authn.%I', t||'_tenant', t);
    EXECUTE format('CREATE POLICY %I ON authn.%I USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))', t||'_tenant', t);
  END LOOP;
END $$;

GRANT SELECT, INSERT, UPDATE, DELETE ON authn.totp_secrets  TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.backup_codes  TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.totp_secrets  TO system_batch;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.backup_codes  TO system_batch;
```

*Notes*: (i) `ON CONFLICT (tenant_id, user_id)` in `postgres.go:24-26` continues to work — the
PK is `(tenant_id, user_id)`; (ii) `user_id` deliberately has **no cross-schema FK** to the
directory (STRUCTURE rule 2 / ADR 002 — the composite-FK pattern only applies *within* authn);
(iii) the `region` value comes from `tenancy.Tenant.Region`, which the store already has.

**R4.2 — The down migration drops both tables with `IF EXISTS` (already correct) and must NOT try
to restore the `uuid` shape** — the previous shape was never valid and never shipped to a
different consumer; restoring it would resurrect D1. Recorded in the migration file comment.

**R4.3 — MFA policy enforcement reads `tenantconfig.Effective` (D4-A unification, already the G1
pattern)**: `mfa.FromEffective(eff)` becomes a real decoder over the keys in R2.1, registered in
authn's policy registration alongside `token.RegisterConfig`
(`modules/authn/internal/token/policy.go:149`) — exactly how `mfa.passkey.uv` is registered today
(`modules/authn/internal/webauthn/policy.go:26-35`).

**R4.4 — Attribute collection (A7) validates server-side ONLY, through a third directory contract
seam** (the flows `AttrSchema` interface at
`modules/authn/internal/flows/interfaces.go:16-17` has no implementation):

```go
type AttributeSchemaReader interface {
    // ActiveSchema returns the tenant's compiled attribute schema (M1.3).
    ActiveSchema(ctx context.Context, tenant tenancy.Tenant) ([]byte, error)
}
type AttributeValidator interface {
    // Validate applies the active schema server-side (requiredness, type,
    // sensitivity, read-only rules) and returns the accepted bag + per-field
    // rule errors. The schema never leaves the directory.
    Validate(ctx context.Context, tenant tenancy.Tenant, existing, input map[string]json.RawMessage) (accepted map[string]json.RawMessage, fieldErrs []FieldError, err error)
}
```

*Why server-side and directory-owned*: the compiled schema + `ValidateBag` live in
`modules/directory/internal/attributeschema` and `attributeschemastore` (both `internal/`), and the
schema is the *only* authority (M1.3's *Done when*). Returning per-field rule errors matches the
reference behaviour (F4.2) and matches the UX `ErrorSpec` contract.

**R4.5 — Registration (A6/A7) needs a `CreateUser`-class directory seam.** `directory/contract`
has `CreateUserRequest` (a DTO, `modules/directory/contract/dto.go:23-24`) but **no writer
interface**; the directory's own writer is `internal/httpapi` + `internal/store`. Add to
`directory/contract`:

```go
type UserWriter interface {
    // Create registers a new user + initial password + initial attributes in ONE
    // directory transaction (outbox + audit in-tx per rule 3), returning the subject.
    Create(ctx context.Context, tenant tenancy.Tenant, req CreateUserRequest) (subject string, err error)
}
```

*Alternative*: expose the admin HTTP API to authn (loopback call). Rejected — cross-module HTTP
call where an in-process contract seam is required by the architecture (`AGENTS.md`/STRUCTURE rule
5, and the boundary test only blesses `/contract` imports, `scripts/check-boundaries.sh:77-78`).

---

## 5. Open questions (for the design docs / user)

1. **Rate-limit + lockout scope for S2**: ship only equalization delay + per-identifier HTTP rate
   limit (recommended, R1.3), or design a lockout policy now? (Affects: does a `mfa`-style
   `authn.login.*` policy key exist in S2?)
2. **`mfa.required = required` on a subject with no TOTP secret and no admin-set grace**: block
   login entirely, or interpose enrolment (A9) first? (R2.5 recommends interpose — matches
   keycloak's required-action ordering — but this is a real product call.)
3. **Passkey-first vs password-first routing at A1** when both are available (the UX set leaves the
   method list tenant-configurable; `021a` §A1 renders a provider list under the identifier).
4. **`mfa.remember_seconds` default**: `0` (always challenge) is the recommended default for an
   enterprise IAM posture; zitadel's default `SecondFactorCheckLifetime` is a convenience default
   we should not copy blindly.
5. **Whether `IdentifierResolver.Route` returns anything at all pre-auth** (R1.1) or A1 simply
   renders every enabled method uniformly and only the POST discriminates — the stricter reading
   of "no enumeration" is the latter; the former is what `021a` §A1's method list implies.

## 6. Sources

| Source | What it supports |
| --- | --- |
| `.refs/kratos/selfservice/strategy/password/login.go:79-81,111` | uniform `NewInvalidCredentialsError` + `RandomDelay` equalization for unknown identifier (F1.2) |
| `.refs/kratos/x/time.go:35-42` | `RandomDelay` bounded-normal shape (R1.2) |
| `.refs/kratos/identity/credentials.go:94-95,138-140` | kratos has no TOTP — only `lookup_secret` + `webauthn` (F2.4) |
| `.refs/kratos/selfservice/flow/login/flow.go:49-132,91,202-204` | typed flow row, lifetime, `ReturnTo` db:"-" + allowlist redirect (F3.2, F3.3) |
| `.refs/kratos/persistence/sql/persister_login.go:76` | flow deleted on completion (F3.2) |
| `.refs/kratos/selfservice/strategy/password/registration.go:99-106,121` | server-side schema load + structured required-field errors (F4.2) |
| `.refs/zitadel/internal/command/user_human_password.go:359-384` | `HumanCheckPassword` command seam + policy gates + tarpit hook (F1.1, F1.3) |
| `.refs/zitadel/internal/config/systemdefaults/tarpit.go:20-34` | escalating tarpit delay (F1.2) |
| `.refs/zitadel/internal/repository/policy/login.go:24-27,36-37` | `ForceMFA`/`IgnoreUnknownUsernames`/check lifetimes as org policy (F1.3, F2.1) |
| `.refs/zitadel/internal/auth/repository/eventsourcing/eventstore/auth_request.go:400,404,833,988` | unknown-user vs invalid-password branching + `ForceMFA` into request (F1.2, F2.1) |
| `.refs/zitadel/internal/command/user_human_otp.go:25,116` | TOTP secret encrypted with `CryptoMFA` key (F2.2) |
| `.refs/zitadel/internal/command/user_human_recovery_codes.go:37,81,172` | recovery codes hashed with password hasher, single-use validate (F2.2, R2.3) |
| `.refs/zitadel/cmd/setup/01_sql/auth.sql:217-229` | `auth.auth_requests` JSONB whole-request persistence (F3.1) |
| `.refs/zitadel/internal/domain/next_step.go:35-196`, `auth_request.go:48` | derived possible-step machine incl. `MFAPromptStep`/`MFAVerificationStep` (F3.1, F2.4) |
| `.refs/zitadel/internal/api/ui/login/renderer.go:254-299` | re-fetch-by-id + `chooseNextStep` re-render with error (F3.4) |
| `.refs/keycloak/server-spi/src/main/java/org/keycloak/models/OTPPolicy.java:38,61,75-76` | OTP parameter policy + non-reusable default (F2.3) |
| `.refs/keycloak/services/src/main/java/org/keycloak/authentication/requiredactions/UpdateTotp.java:72-92` | TOTP as required action + recovery-code chaining (F2.3, F4.1) |
| `.refs/keycloak/server-spi/src/main/java/org/keycloak/credential/` | credential SPI separation from login console (F1.1) |
| `modules/authn/migrations/000001_authn_op.up.sql:36-57` | existing `auth_requests` columns (R3.1) |
| `modules/authn/migrations/000003_authn_webauthn.up.sql:18-111` | the RLS/grant/region/idempotency template `000004` must match (F4.3, R4.1) |
| `modules/authn/migrations/000004_mfa.up.sql` | the defective DDL (F4.3) |
| `modules/authn/internal/keystore/keystore.go:62,287,303,315` | master key + AES-GCM seal/decrypt helpers (R2.2) |
| `modules/authn/internal/mfa/postgres.go:24-26,103-104` | store already assumes PK conflict + `used_at IS NULL` single-use (R4.1) |
| `modules/authn/internal/flows/interfaces.go:16-17`, `handler.go` | `AttrSchema` seam with no implementation; 501 stubs (R4.4) |
| `modules/directory/contract/dto.go:23-24`, `modules/directory/internal/httpapi/handler.go:37` | credential writer exists only internally (R4.5) |
| `docs/STRUCTURE.md:80-91` | rules 8 (tenant_id+region+RLS) and 11 (idempotent SQL) (F4.3) |
| `scripts/check-boundaries.sh:77-78` | only `/contract` imports cross modules (R4.5) |
| `modules/authn/internal/token/policy.go:149-151`, `modules/authn/internal/webauthn/policy.go:26-35` | how authn registers tenantconfig policies (R2.1, R4.3) |
