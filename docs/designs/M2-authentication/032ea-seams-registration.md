# 032ea — Cross-module seams + registration + attribute collection

> **Status**: `APPROVED` — **user, 2026-11-12**. Both grill rounds are recorded (self-grill +
> independent `design-critic`), and every open question in this set is answered.
> **Parent**: [`032e-registration-selfservice.md`](032e-registration-selfservice.md) (shared decisions
> **D-E1…D-E11** live there and bind here) · **Slice**: S4 · **Part**: 3 (`M2`)
> **Research**: [`2026-11-10-technical-registration-selfservice.md`](../../research/2026-11-10-technical-registration-selfservice.md)
> axis 2 (F2.1–F2.11, R2.1–R2.5) + axis 1 R1.1.
> **Wireframes**: [`021b-registration-enrolment.md`](../UX-design/021b-registration-enrolment.md) §A6, §A7.
> **Depends**: `032a` (identity seams) · `032b` (`libs/ui`) · `032c` (sign-in machine) — all built.

## 0. Why we're building this

### Problem statement

M2.5's *Done when* — **"flows collect profile attributes per schema; validation rejections are
server-side and safe"** — cannot be met because three things are missing at once. The registration
handler fetches the attribute schema and throws it away behind a `// TODO: parse schema for form
rendering`, then answers `501 not_implemented` (`modules/authn/internal/flows/handler.go:131-161`).
The seam it calls, `flows.AttrSchema`/`AttributeSchemaReader`, returns raw `[]byte` and **has no
implementation anywhere in the repo** (`modules/authn/internal/flows/interfaces.go:17-19`) — it is a
field on `Deps` that `authn.go` never even sets. And `directory/contract` exposes **no writer seam
at all**: `CreateUserRequest` is a wire DTO (`modules/directory/contract/dto.go:23-30`) that authn
cannot call, so there is no legal way to create a user from the registration flow without either
breaking STRUCTURE rule 5 (reach into `directory/internal`) or duplicating the whole create
sequence in authn. Without the two seams there is no A6, no A7, and nothing for `032eb`/`032ec` to
build their writes on.

### Value

This sub-design delivers the **load-bearing half of M2.5**: the two `directory/contract` seams every
other `032e` sub-design consumes, the shared create/update spine that stops the admin path and the
self-service path drifting apart, and the registration flow itself — A6 creating an account from a
minimal form, A7 collecting the tenant's declared profile attributes with the server as the only
authority. It retires the `032a` §8 Q1 carry-forward (the verified-identifier tenant key finally
gets its producer) and it makes `spec.md` §5.1 `A-register` and `A-attr` demonstrable. Everything
`032eb` (recovery) and `032ec` (account centre) build stands on these seams.

### Criticality & priority

Blast radius if wrong: a create sequence that does not run user → identifiers → credentials →
attributes → outbox → audit in **one** transaction produces partial identities and breaks STRUCTURE
rules 2/3; a seam that returned the compiled schema would push `*regexp.Regexp` and the spec
document across a boundary M1.3 forbids (`attributeschema/types.go:84-97`); a self-service request
type carrying `app_metadata` would let a registering user write their own authorization data,
defeating the M1.3 trust split; and a registration response that revealed "email already in use"
would be an enumeration oracle on the front door. **Priority: this lands first** — `032eb` and
`032ec` are blocked on `UserWriter.SetPassword`, and `M2.5` (*Depends* `UX.6`, `1.3`, `2.2` →
*Done when* "flows collect profile attributes per schema; validation rejections are server-side and
safe") cannot close without A7.

---

## 1. Scope

**In**: `directory/contract` `AttributeSchema` + `UserWriter` + **`UserReader`** (the account/attribute
read model A7, B1 and B2 all need — no reader for `user_metadata` exists today); the
directory-internal shared spine;
the `httpapi` refactor onto it; A6 `/register` + A7 `/register/profile`; the `libs/ui` register
pages; the `authn.login.require_verified_identifier` key; the registration rate-limit instance.

**Out** (owned by siblings): recovery/`Notifier`/mail container → `032eb`; B2–B10, A13–A16,
`WithCurrentSessionID`, nav append → `032ec`; username input on A6 → when a tenant enables it
(`021b` §A6); email-verification gate → deferred (D-E5); **no migration and no DDL in this
sub-design** (see §5).

**Priority & scope check**: product, required by the part's proof gate ⇒ **now**. The tenant-config
key is *not* speculative infra — D-E5 makes this slice its first producer ⇒ **now**. No new
dependencies of any kind.

---

## 2. Decisions

### E1 — how the schema crosses the module boundary

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **Rendering projection + directory-side `Validate`** | Gives authn exactly what a form needs (label, kind, required, enum, bounds) as plain data, and keeps the only validation authority where the compiler lives. Evidence: the compiled `Attr.Rules` embeds `*regexp.Regexp` (`types.go:84-97`), so the struct is neither exportable nor serialisable; `Schema.ValidateBag` is the existing authority (`validate.go:30`). Sharpens research R4.4's `[]byte` sketch. |
| B | Return the raw spec `[]byte` and compile in authn | Duplicates M1.3's compiler, invites drift, ships the schema document to every render, and would import `directory/internal` — forbidden. |
| C | authn calls the directory's admin HTTP API | A cross-module HTTP call where STRUCTURE rule 5 requires an in-process contract seam; `scripts/check-boundaries.sh` only blesses `/contract` imports. |

**D-E2** (index) binds option A.

### E2 — one shared create spine vs two implementations

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **Extract one internal spine; expose `CreateTx` (no app_metadata) + `CreateAdminTx` (adds it)** | `httpapi.createUser` *already* runs the full sequence in one tx (`users.go:23-99`): validate → `validateAndMerge` both bags → `FindActiveUserByEmail` conflict → `InsertUser` → `EnsureTx` → `SetPasswordTx` → `recordMutation`. Extracting it converts a divergence hazard into a shared spine (research F2.5) and makes D-E4 structural: **the self-service entry point has no `app_metadata` parameter to pass.** |
| B | One method taking `AppMetadata` as a parameter | Weaker: D-E4 becomes a convention ("callers must pass nil") rather than a property of the signature — exactly the class of defect the M1.3 trust split exists to prevent. |
| C | Write the sequence a second time in the contract adapter | Duplicates rules 2/3 logic; the two paths drift the first time either changes. Rejected outright (research R2.2). |

### E3 — the A6→A7 hand-off

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **Auto sign-in at A6; A7 is session-gated** (user **Q8**, 2026-11-11) | The password cannot be staged server-side, so the account must be created at A6 anyway; a session already answers "which user". No table, no migration, no token in a URL (no `Referer` surface), back/refresh just works, and it mirrors what `033` already does at its completion sites. |
| B | New `authn.registration_flow` table + `?flow=` token | Carries only "which user, which stage" that a session knows, needs an expiry/cleanup story the repo has no scheduler for, and still creates the account at A6. Superseded by user Q8. |
| C | Single-page A6+A7 | Makes the user type their password twice; contradicts `021b` §A6 ("deliberately not a long form") and §A7's "Step 2 of 2" progress mandate. |

### E4 — the write seams' tenant/region convention

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **`(ctx, tenantID, region, …)` two string params** | Matches the internal store signatures exactly — `identifiers.Ensure(ctx, tenantID, region, userID, typ, raw, verified)` (`store.go:35`), `credentials.SetPasswordTx(ctx, tx, tenantID, region, userID, plaintext)` (`store.go:49`) — and keeps `directory/contract`'s imports at `context`/`errors`/`time`/`encoding/json`. Read-only seams (`CredentialVerifier`) take only `tenantID` because reads need no region (`loginverify/verify.go:185` passes `tenancy.Tenant{ID: tenantID}`); writes do (`identifiers/store.go:38` passes both). |
| B | Take `tenancy.Tenant` (ID+Region) as one value | Also correct, but pulls `libs/tenancy` into `directory/contract` and diverges from every existing contract method's shape. |
| C | Resolve region inside the directory from the tenant row | Hides a real input behind an extra query, and the caller already has it (`issuer.TenantFromContext` → `tenancy.Tenant{ID, Region}`, `libs/tenancy/tenancy.go:25-28`). |

### E5 — duplicate email on registration

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **Uniform copy + status + timing; 409 stays admin-only** (user **Q2**) | OWASP Forgot Password / WSTG IDNT-04: identical response for existent and non-existent accounts, uniform duration, no quick exit. `mapIdentifierErr`'s 409 (`support.go:131`) is correct for an *admin* and an oracle for a *self-registering* caller, so the two paths diverge deliberately at this one point. |
| B | Keep 409 "email already in use" | Better UX, a reliable enumeration oracle on the front door. |
| C | Verify-first so the message is "check your email" | `021b` §A6's own rationale — but the verification gate is deferred (D-E5/Q5), so it is unavailable. |

### E6 — A7 when the schema compiles to zero self-writable attributes

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **Skip A7 entirely; PRG to the next step** | `021b` §A7 states row: *"schema compiled to zero attributes → skip A7 entirely… An empty attribute form is never rendered."* Doc-literal. |
| B | Render an empty form with only `Continue` | Explicitly forbidden by the wireframe; reads as "broken" (the largest abandonment cause). |

### E7 — the registration rate limiter

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **A separate `RegisterLimiter` instance** | `flows.Deps` already carries three instances — `LoginLimiter`, `MFALimiter`, `ReauthLimiter` (`interfaces.go:137-153`) — each with its own key space, initialised in `Handler()` when nil (`handler.go:42-50`). Registration is a fourth *instance*, not a new package: key `tenant‖identifier`, separate window, so a registration burst cannot exhaust the login budget. |
| B | Reuse `LoginLimiter` | Couples two surfaces: N failed registrations would lock a user out of signing in. |

### E8 — where registration renders

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **`libs/ui` pages, via `h.page(...)`** | Matches `032c`: `LoginPage`/`ConsentPage` live in `libs/ui/pages.go` and are rendered by `h.page(w, r, "login", "Sign in", ui.LoginPage{…})` (`signin.go:352`), with `Field.Body` built from `ui.RenderPartial("a-input", …)` (`signin.go:342`). The legacy `flows/templates/register.html` + `map[string]interface{}` execution (`handler.go:143-150`) is the pattern `032c` retired. |
| B | Keep rewriting `flows/templates/register.html` | Two rendering contracts coexist; registration would be the only flow on the retired path. |

**No `020b` amendment is required** (index §13): `Field`, `Input`, `PasswordInput`, `Select`,
`Option`, `RadioGroup`, `FormSummary`, `Progress`, `Link`, `Button` all already exist in
`libs/ui/components.go:107-350`. A7 is a *composition* of existing parts, not a new component.

---

## 3. Package & file layout

### Created

| Path | Contents |
| --- | --- |
| `modules/directory/contract/schema.go` | `FieldDescriptor`, `FieldError`, `AttributeSchema`, `ErrNoActiveSchema` (§4.1, §8 Q14 = A) |
| `modules/directory/contract/userwriter.go` | `UserWriter`, `CreateUserSelfRequest`, `ErrEmailTaken` (§4.2) |
| `modules/directory/contract/userreader.go` | `UserReader`, `AccountProfile` (§4.3) |
| `modules/directory/internal/users/service.go` | the shared spine (§5) |
| `modules/directory/internal/users/service_test.go` | unit tests for arg assembly/validation |
| `modules/directory/schema.go` | `NewAttributeSchemaReader(pool, log) contract.AttributeSchema` — mirrors `login.go:13-21` |
| `modules/directory/userwriter.go` | `NewUserWriter(deps) contract.UserWriter` and `NewUserReader(pool) contract.UserReader` — same wiring style as `login.go:13-21`; one concrete type may satisfy both (the `loginverify` precedent) |
| `modules/authn/internal/flows/register.go` | A6/A7 handlers (§6) — replaces the stubs in `handler.go` |
| `modules/authn/internal/flows/register_passkey.go` | A8 handlers `passkeyGET`/`passkeyPOST` (§6.1) — new |
| `modules/authn/internal/flows/register_test.go` | U1–U21 |
| `modules/authn/internal/flows/register_integration_test.go` | I1–I17 (`//go:build integration`) |
| `libs/ui/templates/pages/register.html` | A6 page |
| `libs/ui/templates/pages/register-profile.html` | A7 page |
| `libs/ui/templates/pages/register-passkey.html` | A8 page (`021b` §A8 primer + Create/Skip + confirmation state) |

### Modified

| Path | Change |
| --- | --- |
| `modules/directory/internal/httpapi/users.go` | `createUser` delegates to `users.Service.CreateAdminTx`; the handler keeps only HTTP concerns (decode, field validation, error mapping) |
| `modules/directory/internal/httpapi/support.go` | no change — `FieldError`/`unprocessable`/`mapIdentifierErr` stay as-is and are *mirrored* by `contract.FieldError` |
| `modules/directory/internal/users/service.go` | `ErrNoActiveSchema` (`:34-36`) becomes an **alias** of `contract.ErrNoActiveSchema` — one sentinel, two names, so `errors.Is` keeps matching in `internal/httpapi` with zero call-site change (**§8 Q14 = A**) |
| `modules/authn/internal/flows/interfaces.go` | **replace** `AttributeSchemaReader` (`:17-19`) with `contract.AttributeSchema`; `Deps` gains `Attrs contract.AttributeSchema`, `Users contract.UserWriter`, `RegisterLimiter limiter`, and `SessionCreate SessionCreator` (**C9**, Q6=A) |
| `modules/authn/internal/session/store.go` | new `Start(ctx, in NewSession) (Session, error)` — self-opening tx mirroring `EndSession` (`:425`); satisfies `flows.SessionCreator` (**C9**) |
| `modules/authn/internal/flows/handler.go` | `registerForm`/`registerSubmit` (`:127-161`) become thin dispatch into `register.go`; two `/register/passkey` cases added beside the `/register/mfa` pair (`:77-81`); `Handler()` default-initialises `RegisterLimiter` (`:42-50` block) |
| `modules/authn/authn.go` | `Deps` gains `Attrs contract.AttributeSchema` + `Users contract.UserWriter`; passed into `flows.Deps` at `:222-236` together with `SessionCreate: sessions` (**C9** — the store already built at `:117`); `RegisterConfig` (`:49-57`) chains the new `flows.RegisterConfig` |
| `modules/authn/internal/flows/policy.go` | **new file** — `RegisterConfig(reg)` declaring `authn.login.require_verified_identifier` (§7) |
| `cmd/asmita/authn.go` | wires `directory.NewAttributeSchemaReader(...)` and `directory.NewUserWriter(...)` into `authn.Deps` beside `Credentials:` (`:48`) |
| `libs/ui/pages.go` | adds `RegisterPage`, `RegisterProfilePage` and `RegisterPasskeyPage` (§6.2) |
| `libs/ui/static/ui.js` | adds the `data-a-passkey-create` hook that drives `/webauthn/registration/{begin,finish}` (§6.2/§6.4a; **Q9 = A**, C12) |
| `modules/directory/README.md`, `modules/authn/README.md` | new seams, routes, key (§13) |
| `docs/STRUCTURE.md` §5 | the new key's env/config note if any (none — the key is tenant config, not env) |

**Files deliberately untouched**: `attributeschema/*` (compiler unchanged), `attrs.go`
(`validateAndMerge` keeps working — the seam reuses it), `identifiers/*`, `credentials/*`,
`000002`/`000003`/`000004` migrations.

---

## 4. The seams (verbatim)

### 4.1 `modules/directory/contract/schema.go`

```go
package contract

import (
	"context"
	"encoding/json"
)

// FieldDescriptor is the RENDERING projection of one compiled attribute. The
// compiled schema (internal/attributeschema.Schema, whose Rules embed
// *regexp.Regexp) never crosses this boundary, and neither does the spec
// document — M1.3 keeps both inside the directory (D-E2). PatternText is a
// display hint ONLY: enforcement is Validate's job, never the caller's.
type FieldDescriptor struct {
	Name        string          `json:"name"`
	Bag         string          `json:"bag"`   // "user_metadata" | "app_metadata"
	Kind        string          `json:"kind"`  // attributeschema.Kind.String()
	Required    bool            `json:"required"`
	Sensitive   bool            `json:"sensitive"`
	WritableBy  string          `json:"writable_by"` // "admin" | "self" | "none"
	ReadableBy  string          `json:"readable_by"`
	DisplayName string          `json:"display_name"`
	Description string          `json:"description,omitempty"`
	ReadOnly    bool            `json:"read_only"` // WritableBy == "none"
	Enum        []string        `json:"enum,omitempty"`
	MinLength   int             `json:"min_length,omitempty"`
	MaxLength   int             `json:"max_length,omitempty"`
	PatternText string          `json:"pattern,omitempty"`
	MinNumber   string          `json:"min_number,omitempty"`
	MaxNumber   string          `json:"max_number,omitempty"`
	MinDate     string          `json:"min_date,omitempty"`
	MaxDate     string          `json:"max_date,omitempty"`
	MaxItems    int             `json:"max_items,omitempty"`
	Default     json.RawMessage `json:"default,omitempty"`
}

// FieldError is one per-field rejection. It is byte-compatible with the
// directory's existing HTTP shape (internal/httpapi FieldError{Pointer,Detail})
// so a form summary built from either renders identically.
type FieldError struct {
	Pointer string `json:"pointer"` // JSON-Pointer to the field, "/given_name"
	Detail  string `json:"detail"`  // human-readable, never echoes the value
}

// AttributeSchema is the M1.3 schema's cross-module surface: what a form may
// render, and the single authority that decides what a submission accepts.
type AttributeSchema interface {
	// Fields returns the tenant's active schema projected for rendering, in
	// declaration order (Keycloak guiOrder precedence).
	//
	// PROJECTION RULE (§8 Q1, answered A 2026-11-11) — one rule, computed
	// here, derived from the schema's own two axes; a caller never re-derives
	// it:
	//
	//	readable_by=self   && writable_by=self            => EDITABLE
	//	readable_by=self   && writable_by=admin | none    => READONLY
	//	                                    (rendered, disabled,
	//	                                     hint "Managed by your administrator")
	//	readable_by=admin | none  (any writable_by)       => HIDDEN
	//	                                    (NOT returned at all)
	//
	// Both axes are always concrete by the time they reach here: writable_by
	// defaults to admin and readable_by defaults to writable_by
	// (attributeschema/compile.go:136-148, normalized at :175), so a schema
	// that says nothing renders nothing to self-service — deny-closed by
	// default.
	//
	// Deny-closed: an unreadable spec or a compile failure returns an error —
	// NEVER an empty slice, so a caller can never mistake "broken" for
	// "nothing to collect" (which would skip A7 incorrectly). The ONE
	// exception is `contract.ErrNoActiveSchema` (§8 Q14 = A): "no version is
	// published" is an *unconfigured* state, not a fault, and is exactly what
	// `httpapi/attrs.go` already reports as 422 rather than 500 — callers map
	// it to an empty list and every other error stays fatal. An empty result
	// on a SUCCESS means "the schema genuinely has nothing a user may see",
	// which is a different fact and is what makes A7 skip.
	Fields(ctx context.Context, tenantID string) ([]FieldDescriptor, error)

	// Validate applies the tenant's active schema server-side and returns the
	// accepted bag plus per-field rule errors. This is THE ONLY VALIDATION
	// AUTHORITY for attribute input (M1.3, D-E2).
	//
	// It LOADS the subject's current bag itself (directory-owned data, read
	// under the caller's tenant context) so no caller ever has to fetch
	// `user_metadata` to validate against it — there was no such reader in
	// the repo before this design, and inventing one per caller would push
	// the merge rule to N sites. requiredness is enforced on the MERGED
	// result, so a user cannot drop a required attribute (index O5).
	//
	// accepted is the merged result the caller must persist. fieldErrs is
	// empty on success. An error is infrastructure — deny-closed: the caller
	// must reject the submission, never fall back to accepting it. input
	// values are never echoed in fieldErrs.
	Validate(ctx context.Context, tenantID, subject, bag string,
		input map[string]json.RawMessage) (accepted map[string]json.RawMessage, fieldErrs []FieldError, err error)
}
```

**Deny-closed note (grill-relevant):** `Fields` returning `(nil, nil)` on "no active schema" would
make A7 skip itself on a transient error. The signature therefore returns `error` for *every*
failure and `[]FieldDescriptor{}` (non-nil, len 0) only for a genuinely empty schema — the caller
distinguishes them with `err != nil`. **Q14 = A (2026-11-13) narrows this without weakening it:**
`contract.ErrNoActiveSchema` is the single error a caller may translate into `[]` (it means *no
version is published*, a configuration state, not a fault); every other error still means fatal.
A caller that ignored the distinction would still be wrong — it must test for that one sentinel
with `errors.Is`, never for `err == nil`.

### 4.2 `modules/directory/contract/userwriter.go`

```go
package contract

import (
	"context"
	"encoding/json"
	"errors"
)

// ErrEmailTaken is returned when the tenant already has an ACTIVE user with
// this email. It exists so the ADMIN path can map it to 409; the self-service
// registration path must NOT surface it (D-E6 as answered by §8 Q5 A: the
// duplicate takes the same exit as success — same status, same Location, same
// body, cookie on both — so this error never reaches the response).
var ErrEmailTaken = errors.New("directory: email already in use")

// CreateUserSelfRequest is the registration form body. AppMetadata is
// deliberately ABSENT: no self-service code path can name the field, so a
// registering user cannot write authorization data (D-E4).
type CreateUserSelfRequest struct {
	Email        string          `json:"email"`
	Name         string          `json:"name"`
	Username     string          `json:"username,omitempty"`
	Password     string          `json:"password"`
	UserMetadata json.RawMessage `json:"user_metadata,omitempty"`
}

// UserWriter is the directory-owned write surface for self-service and the
// shared admin spine (D-E1). Every method runs its whole body in ONE
// transaction — user, identifiers, credentials, attributes, outbox and audit
// commit or roll back together (STRUCTURE rules 2/3).
type UserWriter interface {
	// CreateSelf registers a user from A6/A7 in one transaction: validate →
	// conflict check → InsertUser → identifiers (verified=FALSE, D-E5) →
	// SetPasswordTx — ONLY WHEN req.Password != "" (§8 Q2 A: A6's "Use a
	// passkey" branch omits it, so passkey-only signup produces a user with no
	// credentials row; the directory still enforces tenants.password_policy on
	// whatever IS supplied, and the admin path already guards the same way at
	// httpapi/users.go:83) → user_metadata via the active schema → outbox +
	// audit sharing one event_id.
	//
	// A PasswordSet==false user is legitimate: AccountProfile.PasswordSet
	// reports it, B3 renders "set a password", and A11 recovery creates the
	// first credential (032eb §9 Q2).
	//
	// Failures: ErrEmailTaken for a duplicate address (the CALLER decides how
	// to present it — self-registration must stay uniform); a FieldError slice
	// is NOT returned here because attribute validation happens on A7's own
	// submit through AttributeSchema.Validate; every other error is
	// infrastructure (deny-closed, nothing committed). The password appears in
	// no returned error.
	CreateSelf(ctx context.Context, tenantID, region string, req CreateUserSelfRequest) (subject string, err error)

	// UpdateProfile merges input into user_metadata under the active schema.
	// accepted is the merged bag to persist; validation already happened via
	// AttributeSchema.Validate — this method re-runs it deny-closed so a caller
	// cannot skip it. app_metadata is never read or written here.
	UpdateProfile(ctx context.Context, tenantID, region, subject string,
		input map[string]json.RawMessage) (accepted map[string]json.RawMessage, fieldErrs []FieldError, err error)

	// SetPassword replaces the subject's password in one transaction:
	// directory-enforced tenants.password_policy → argon2id hash → outbox +
	// audit. It does NOT touch sessions (the caller owns session containment —
	// authn holds SessionWriter). The plaintext appears in no error or audit row.
	SetPassword(ctx context.Context, tenantID, region, subject, newPassword string) error
}
```

**Why `SetPassword` does not revoke sessions:** revocation lives in `authn` (`SessionWriter`,
`GlobalRevoker`) and the *caller* is authn, so containment stays in-process with no cross-module
callback (STRUCTURE rule 5). `032ec` B3 wires the two together.

### 4.3 `modules/directory/contract/userreader.go`

```go
package contract

import (
	"context"
	"encoding/json"
)

// IdentifierRow is one sign-in identifier as B4 renders it (032ec §9.1, C3).
type IdentifierRow struct {
	Type     string `json:"type"`     // username | email | phone
	Value    string `json:"value"`
	Verified bool   `json:"verified"` // false ⇒ renders the pending region
	Enabled  bool   `json:"enabled"`  // in the tenant's enabled_identifier_types
}

// AccountProfile is the self-service read model: the identity line B1 draws,
// the current attribute values A7/B2 pre-fill from, the identifiers B4 lists,
// and the flags the security posture strip reports. It carries no
// app_metadata (D-E4's trust split applies to reads too — a self-service
// caller has no business seeing it).
type AccountProfile struct {
	Subject     string          `json:"subject"`
	Name        string          `json:"name"`
	Username    string          `json:"username,omitempty"`   // "" when absent
	Email       string          `json:"email,omitempty"`      // canonical email, "" when absent
	Phone       string          `json:"phone,omitempty"`
	Status      string          `json:"status"`               // "active" | "disabled"
	Region      string          `json:"region"`
	PasswordSet bool            `json:"password_set"`
	// UserMetadata is the subject's own bag FILTERED to readable_by == self
	// (§8 Q1): a hidden attribute's VALUE is as hidden as its label, or
	// Fields would suppress the label while Account leaked the value. The
	// raw bag stays in the directory; Validate loads it itself for the merge.
	UserMetadata json.RawMessage `json:"user_metadata"`
	Identifiers []IdentifierRow `json:"identifiers"`          // B4's list (032ec C3)
}

// UserReader is the directory-owned read model behind A7, B1 and B2 (032ea
// §4.3). It returns ErrUserNotFound for an unknown or non-active subject —
// the caller maps that to a 404/302, never to an empty profile (an empty
// profile would render "no name, no email" and look like a real account).
type UserReader interface {
	Account(ctx context.Context, tenantID, subject string) (AccountProfile, error)
}
```

**Why one reader instead of three:** A7 pre-fills, B1 renders the identity line + posture strip,
and B2 renders the editable bag — three call sites, one row set. Splitting them would be three
queries for the same `directory.users` + `directory.identifiers` read, and a fourth caller (any
future self-service page) would have to invent a fourth.

---

## 5. The shared spine (verbatim) — **no DDL in this sub-design**

`modules/directory/internal/users/service.go`:

```go
// Package users holds the shared user create/update spine (032ea D-E3): one
// implementation of the sequence, consumed by BOTH the admin HTTP handler and
// contract.UserWriter, so the two paths cannot drift (research F2.5).
package users

type Service struct {
	pool    *pgxpool.Pool
	schema  *attributeschemastore.Store
	ids     *identifiers.Store
	creds   *credentials.Store
	outbox  *outbox.Appender
	audit   auditcontract.AuditRecorder
	log     *slog.Logger
}

// CreateArgs is the shared input. NOTE: no AppMetadata field exists here.
func (s *Service) CreateTx(ctx context.Context, tx pgx.Tx, tenantID, region string, a CreateArgs) (subject string, err error)

// CreateAdminTx is the admin-only variant: identical, plus app_metadata.
func (s *Service) CreateAdminTx(ctx context.Context, tx pgx.Tx, tenantID, region string, a CreateArgs, appMetadata json.RawMessage) (subject string, err error)

// both funnel into:
func (s *Service) createTx(ctx context.Context, tx pgx.Tx, tenantID, region string, a CreateArgs, appMetadata json.RawMessage) (string, error)
```

`createTx` executes, **in this order, inside the caller's single transaction**:

1. `normalizeEmail(a.Email)` + trim `a.Name` → `FieldError`s on `/email`, `/name` (the existing
   vocabulary, `httpapi/users.go:25-34`), **`name == ""` ⇒ `/name "must not be empty"` on BOTH
   paths** (`httpapi/users.go:32-35`). This is why A6 must render a name field (§8 Q3, answered A
   2026-11-11): `RegisterPage` carries `NameField`, and the A6 diagram's `ParseForm → email, name,
   password, confirm, method` already reads it. Without that field every self-registration would
   422 on `/name`.
1a. **(Q17 = A, 2026-11-15) `if a.Password != ""` → `creds.CheckPasswordPolicyTx(ctx, tx, tenantID,
   []byte(a.Password))` → a policy miss ⇒ `mapPasswordErr` ⇒ `FieldError /password`.** This is a
   **read-only** verdict — read `tenants.password_policy`, `Parse`, `Validate`, write nothing — and
   it must precede **every** account-existence signal: step 3's `FindActiveUserByEmail` and step
   5's `identifiers_unique` 23505 both announce whether the address is taken. The original order
   ran the policy at step 6, *after* them, so a hand-crafted POST with a deliberately short
   password answered **uniform 303** when the address was taken and **422 `/password`** when it
   was free — a single-request enumeration oracle that D-E6 and §8 Q5 A (*"an attacker making one
   request learns nothing"*) forbid. With the verdict hoisted, **for a fixed submission the
   response shape no longer varies with existence**: an input or policy problem 422s whatever the
   address, and a valid submission 303s whatever the address. `SetPasswordTx` (step 6) keeps its
   own check — it is also `users.SetPassword`'s and `credentials.Store.SetPassword`'s only
   enforcement — but both now share ONE private read+parse+validate helper, so the policy document
   is parsed in one place. Costs: two extra cheap `SELECT password_policy` on a password-bearing
   create (no argon2 — hashing still happens only at step 6, so §6.3's decoy and **U11** are
   untouched), and the **admin** path's precedence changes with it: a weak password *plus* a taken
   address now answers 422 `/password` instead of 409 `ErrEmailTaken` — strictly more useful to
   the caller, and no `httpapi` test asserts the old precedence.

   ```go
   // modules/directory/internal/credentials/store.go
   // CheckPasswordPolicyTx evaluates the tenant's password policy on the CALLER's
   // transaction and writes nothing (032ea §5 step 1a — Q17 A: the policy verdict
   // must not depend on whether the address already exists).
   func (s *Store) CheckPasswordPolicyTx(ctx context.Context, tx pgx.Tx, tenantID string, plaintext []byte) error
   ```

2. `schema.validateAndMergeTx(ctx, tx, "user_metadata", nil, a.UserMetadata)` → accepted bag +
   `[]FieldError`. *Zero attributes / empty bag ⇒ `{}`*.
3. `store.FindActiveUserByEmail(ctx, tx, email)` → if found, `contract.ErrEmailTaken`.
4. `store.InsertUser(ctx, tx, UserRow{…, Status: "active", Region: region})`.
5. `ids.EnsureTx(ctx, tx, tenantID, region, userID, "email", email, **false**)` — **`verified=false`
   is the self-service value (D-E5)**; `CreateAdminTx` passes `true` (today's behaviour,
   `httpapi/users.go:81`). Username, when present, is `EnsureTx`'d the same way (the `@` guard
   inside `EnsureTx` already rejects it — `032a` §8 Q3).
6. **`if a.Password != ""`** → `creds.SetPasswordTx(ctx, tx, tenantID, region, userID,
   []byte(a.Password))` — the directory parses `tenants.password_policy` deny-closed and enforces
   it here (research F2.7); authn never reimplements policy. **The guard is the passkey-only
   branch (§8 Q2 A)** and mirrors the admin handler's existing `if req.Password != ""`
   (`httpapi/users.go:83`) — an empty password must skip the step, not reach the policy and fail
   on its own minimum. `CreateAdminTx` never passes an empty password (the admin API requires one),
   so the guard changes nothing on that path.
7. `recordMutation(ctx, tx, action, subject, "user", userID)` — outbox row **and** audit row
   sharing one `event_id`, metadata only, no PII (`httpapi/support.go:91-125`), actor `a.Actor`.
   **The subject is pinned, never a bare string** (the catalog is `directory/internal/outbox/subjects.go`):
   `CreateSelf`/`CreateAdminTx` ⇒ action `"user.create"` / subject `outbox.SubjectUserCreated`
   (today's values, `httpapi/users.go:90`); `UpdateProfile` (A7 + B2) ⇒ `"user.update"` /
   `outbox.SubjectUserUpdated` (`httpapi/users.go:231`); `SetPassword` (B3) ⇒ `"user.update"` /
   `outbox.SubjectUserUpdated` with payload field `field:"password"` — there is **no** dedicated
   `iam.v1.credential.*` subject in the catalog and adding one is not this slice's call.

**Rollback:** any step's error aborts the tx; `httpapi` already runs inside `h.begin(ctx)` and the
contract adapter opens its own `tenancy.Begin` and defers `Rollback` — the same
`loginverify/verify.go:185-189` posture. Nothing partial can be observed.

**Concurrency (the arbiter is `identifiers_unique`, NOT `users.email`):** `directory.users.email`
is `text NOT NULL` with **no unique constraint** — M1.5 decision A made uniqueness *code-enforced*
explicitly (`000002_directory_data_model.up.sql:6` *"uniqueness is CODE-enforced at M1.5, NO DB
unique here"*, restated at `:53`), and this slice does not reverse that decision. Two simultaneous
registrations for the same address both pass step 3 (`FindActiveUserByEmail` sees no row yet) and
both `InsertUser` successfully. The arbiter is step 5:

> `CONSTRAINT identifiers_unique UNIQUE (tenant_id, type, normalized_value)`
> — `modules/directory/migrations/000004_credentials.up.sql:50`

The loser's `EnsureTx` takes a unique violation, the whole tx rolls back (so the duplicate
`users` row disappears with it — nothing partial is observable), and `createTx` **maps the
violation by constraint and type**:

| Violation | Mapped to |
| --- | --- |
| `23505` on `identifiers_unique` with `type = 'email'` | `contract.ErrEmailTaken` → the uniform branch (D-E6), **never a 500** |
| `23505` on `identifiers_unique` with `type = 'username'` | `FieldError /username` (a taken username is a field problem, not an account-level one) |
| any other error | 500, deny-closed |

Detection is `errors.As` into `*pgconn.PgError` with `Code == "23505"` **and**
`ConstraintName == "identifiers_unique"` — a bare `23505` check would also swallow an unrelated
violation and misreport it as a duplicate address. No advisory locks, no `SELECT … FOR UPDATE` —
the constraint is the authority, and it is the one that actually exists.

**Migration / rollback of the schema itself:** **none** — this sub-design adds no tables, no
columns, no indexes. Rollback = revert the code; data written by `CreateSelf` is ordinary
`directory.users`/`identifiers`/`credentials` rows already shaped by `000002`/`000004`.

---

## 6. The registration flow

### 6.1 Routes (A6 / A7 / A8)

Registered by the existing suffix switch in `handler.go:76-102` — **order is load-bearing**:
`/register/mfa` and `/register/backup-codes` are matched *before* `/register` (the comment at
`:77-78` already records why), and `/register/profile` is added **before** `/register` too —
`strings.HasSuffix("/register/profile", "/register")` is false, so either order works, but each
case is placed with its siblings for readability. `/register/passkey` joins them for the same
reason.

| Route | Method | Handler | Gate |
| --- | --- | --- | --- |
| `/register` | GET | `registerGET` (A6) | none |
| `/register` | POST | `registerPOST` (A6) | `RegisterLimiter` |
| `/register/profile` | GET | `profileGET` (A7) | **session required** (`SessionResolver.Resolve`) |
| `/register/profile` | POST | `profilePOST` (A7) | session + `RegisterLimiter` |
| `/register/passkey` | GET | `passkeyGET` (A8) | **session required** |
| `/register/passkey` | POST | `passkeyPOST` (A8) | session |

**A8 placement (§8 Q2 follow-up, answered A 2026-11-11).** `/register/passkey` is added as the
missing sibling of `/register/mfa` and `/register/backup-codes`, **before** the `/register` case in
the suffix switch for the same load-bearing reason recorded at `handler.go:77-78`
(`strings.HasSuffix("/register/passkey", "/register")` is false, but it sits with its siblings).
It is reached from A7 through `nextRegistrationStep` (§6.4a) — **both** A7 exits, the `len==0`
skip and the successful submit — and hands off to the unchanged `nextAfterProfile(r)`. A8
inserts itself between A7 and that helper and replaces nothing; when `PasskeyDeps.Enabled` is
false the wrapper collapses to today's behaviour exactly.

### 6.2 `libs/ui/pages.go` additions

```go
// RegisterPage is the A6 data (021b §A6): identifier + method choice only.
// Method == "passkey" ⇒ PasswordField/ConfirmField are NOT rendered and the
// POST omits them (§8 Q2 A); Method == "password" renders both, and an unknown
// value is rejected with FieldError /method (§7).
type RegisterPage struct {
	Action          string // public POST URL
	EmailField      Field  // Body = RenderPartial("a-input", …), autocomplete="email"
	NameField       Field  // §8 Q3 A: the identity name, REQUIRED (021b §A7's "* Full name"
	                    // moved one stage earlier — `name` is reserved/column-backed, so it
	                    // can NEVER be a schema attribute, and §A7 may be skipped entirely)
	MethodGroup     RadioGroup // "passkey" | "password" — ALWAYS a non-passkey path (021b §A6)
	                    // Q20 = A (2026-11-15): the PASSKEY option is conditional — rendered
	                    // only when PasskeyDeps.Enabled is true (021b §A6 draws it "shown
	                    // first when available"), so an unservable deployment renders the
	                    // password choice alone and cannot dead-end into a zero-credential
	                    // account. Value defaults to "password" either way.
	PasswordField   Field  // rendered only when password chosen (server-rendered, no JS gate)
	ConfirmField    Field  // second password row, autocomplete="new-password"
	Alternate       Link   // "Sign in" → /login
	Summary         FormSummary
	Submit          Button // "Create account"
}

// RegisterPasskeyPage is the A8 data (021b §A8): a benefits primer, a primary
// "Create a passkey" button that drives the EXISTING /webauthn/registration/*
// pair, an unconditional "Skip for now", and a post-creation confirmation
// state (a-alert success, not a toast — 021b §A8 Q6).
type RegisterPasskeyPage struct {
	Action   string // POST /register/passkey (skip) — the ceremony itself is fetched, not a form post
	Next     Link   // where Skip/Continue goes (nextAfterProfile)
	Skip     Button // "Skip for now" — UNCONDITIONAL (§8 Q2: zero-credential window accepted)
	Create   Button // "Create a passkey" → navigator.credentials.create()
	Confirm  bool   // true on the post-creation state
	Summary  FormSummary
	Help     Link   // "Need help? What is a passkey?"
}

// RegisterProfilePage is the A7 data (021b §A7): one Field per compiled
// attribute, ordered required → optional → sensitive.
type RegisterProfilePage struct {
	Action   string
	Step     Progress // "Step 2 of 2" — mandatory (021b §A7)
	Fields   []Field  // Body = RenderPartial("a-input" | "a-select" | …)
	// NOTE (§8 Q3 A): NO fixed "Full name" row here even though 021b §A7 draws
	// one — `name` is reserved (attributeschema/compile.go:25), so it is not a
	// schema attribute, and the identity name is collected at A6 instead. A7
	// renders the compiled bag only, so its "skip entirely when empty" state
	// (021b §A7) still holds.
	Summary  FormSummary
	Submit   Button // "Continue"
	Help     Link   // "Need help? Contact your admin"
}
```

The **schema→`[]Field` mapping** is a pure function in `flows/register.go` (not a new `libs/ui`
component — §2 E8):

```go
// descriptorField projects one contract.FieldDescriptor onto a ui.Field.
//
// Kind → control: string/text · email/email · phone/tel · number/number ·
// date/date · uri/url → a-input; boolean → a-checkbox; enum ≤4 options →
// a-radio-group, >4 → a-select; array → a-textarea (§8 Q16 = A — `array` is a
// free-form string list: compile.go:280-282 rejects `rules.enum` for it, so it
// NEVER has an option set and a checkbox set would render empty).
//
// A returned Field with an EMPTY Label is SELF-WRAPPING (§11 C40): its Body
// carries the whole row — a-radio-group's fieldset+legend, a-checkbox's own
// label, or the read-only static block. register-profile.html renders
// `{{if .Label}}a-field{{else}}{{.Body}}{{end}}` because a-field ALWAYS emits
// `<label for>`, which would orphan (no control), duplicate the legend, or
// point at a non-labelable element. Rows WITH a Label are the a-field-wrapped
// ones (a-input / a-select).
//
// ReadOnly ⇒ static text, never a disabled input (021b §A7), hint
// "Managed by your administrator". Sensitive ⇒ Description is the hint
// ("Visible to admins" when the descriptor carries none).
// Empty submitted value ⇒ null, never "" (§11 C38).
// Ordering: required → optional → sensitive, stable (021b §A7; §11 C39).
func descriptorField(d contract.FieldDescriptor, vals []string, fieldErr string) (ui.Field, error)
```

### 6.3 A6 data flow

```
GET  /register                       POST /register  (RegisterLimiter.Allow(tenant‖email))
  │  AttrSchema.Fields(tenant)          │  ParseForm → email, name, password, confirm, method
  │  render RegisterPage                │   (name ← NameField, §8 Q3 A — required, 422 /name)
  │  ErrNoActiveSchema ⇒ [] (§8 Q14=A); │  method ⇒ passkey: password/confirm forced "" (Q15 A)
  │  any other err ⇒ terminal 500       │  method=password + empty ⇒ 422 /password (Q15 A)
  │                                     │  password != confirm ⇒ 422 /password_confirm
  │  render RegisterPage                │  unknown method ⇒ 422 /method (§7)
  │                                     │  UserWriter.CreateSelf(tenantID, region, req)
  │                                     │    ├ ErrEmailTaken ⇒ UNIFORM response (§8 Q5 A):
  │                                     │    │   SAME status, SAME Location, SAME body as
  │                                     │    │   success — no 409, no field error, and no 200
  │                                     │    │   hedge page (there is no email step to hedge
  │                                     │    │   toward under D-E7/Q8)
  │                                     │    ├ 23505 identifiers_unique (type=email) ⇒
  │                                     │    │   ErrEmailTaken ⇒ the SAME uniform response
  │                                     │    │   (this is the race loser — see §5 Concurrency)
  │                                     │    ├ 23505 identifiers_unique (type=username) ⇒
  │                                     │    │   FieldError /username
  │                                     │    ├ FieldError(s) ⇒ 422 + FormSummary + values preserved
  │                                     │    └ other err ⇒ 500 (deny-closed)
  │                                     │  set the session cookie (033 helper, 5th completion
  │                                     │    site) — SUCCESS writes the session ROW; the
  │                                     │    duplicate sets the SAME cookie for an id that has
  │                                     │    NO row (§8 Q4) and therefore resolves to nothing
  │                                     │  303 → /register/profile   on BOTH branches, byte-
  │                                     │    identical status + Location + body (§8 Q5 A);
  │                                     │    OIDC: keep authRequestID
```

**Uniformity discipline (D-E6 as answered by §8 Q5 A):** both branches take the **same three
exit attributes** — status `303`, `Location: /register/profile`, empty body — plus a `Set-Cookie`
of the same shape. The only difference between them is inside the response the *caller cannot
observe*: whether the session id has a row behind it. Two mechanisms make them indistinguishable:

1. **Timing** — the duplicate branch performs the *same class of work* as success before answering
   (resolve, conflict-check, then answer) and never takes a quick exit (OWASP: *"the same logic is
   followed, instead of using a quick exit method"*). The success path is heavier (insert + hash),
   so `registerPOST` runs one decoy argon2 on the duplicate branch, following the
   `loginverify.equalize` precedent (`loginverify/verify.go:98-109`). **U11** asserts both branches
   execute exactly one argon2.
2. **A cookie on both branches** — `Set-Cookie` is emitted unconditionally, before the branch is
   known, so its presence is not a signal. On the duplicate branch the id has no session row, so
   §6.4's existing `Resolve → nil ⇒ 302 /register` handles it exactly as it handles an expired
   session. **U10** asserts the cookie on both and the row on one.

**What this does and does not hide (recorded honestly, §8 Q5):** a caller who issues **one**
request learns nothing — status, location, body, headers and timing are identical. A caller who
*follows* the redirect can still tell the two apart, because the success branch lands on A7's
attribute form and the duplicate is bounced back to `/register` by `Resolve → nil`. Closing that
would require a session row for a duplicate (§8 Q4 forbids it) or an email-verification step (D-E7
eliminated it). This is the boundary the user accepted when choosing immediate activation, not a
defect the implementer should try to engineer around.

**Auto sign-in (D-E7/Q8):** the session cookie is set here — the **fifth** completion site alongside
`033`'s four (`033` D21). `033`'s cookie helper is called with the same `Insecure` matrix.

**The `method=passkey` branch (§8 Q2, answered A 2026-11-11):**

```
method=passkey → req.Password == "" (password + confirm fields were never rendered)
              → step 6 SKIPPED (no credentials row is written)
              → identical everything else: insert, identifiers, outbox, audit, session
              → 303 → /register/profile   (unchanged — A8 comes AFTER A7, per 021b:316)
```

The ceremony does **not** run on A6: `/webauthn/registration/begin` requires a live session
(`webauthn/flows.go:69` → `sessionCtx`) which does not exist until this POST commits, and `begin`/
`finish` are POST-only APIs (`webauthn/handler.go:157-160`), so there is no page to "return" from.
PRG (`032c`) rules out running it from the submitting form. It therefore runs at **A8** — the
sequential stage `021b:316` places after A7.

**Zero-credential window (accepted, with its mitigation named):** abandoning the flow after this
POST and before A8 leaves an account with neither password nor passkey. Accepted on the record:
sign-in is impossible until **A11** recovery creates the first credential from the address the
user just typed (`032eb` §9 Q2 — *issue the code and let `SetPassword` create the credential*).
A8's `Skip for now` therefore stays **unconditional**, exactly as `021b` §A8 draws it (*"Offer
(never force)"*, `R` §4) — no credential-counting seam is added to enforce a gate the design does
not want.

### 6.4 A7 data flow

```
GET  /register/profile                POST /register/profile
  │  Resolve → nil ⇒ 302 /register      │  Resolve → nil ⇒ 302 /register (never a 500)
  │  AttrSchema.Fields (§7 / Q14=A)     │  AttrSchema.Fields → if len==0 ⇒ 303 (E6: skip → §6.4a)
  │  len==0 ⇒ 303 → nextRegStep (§6.4a) │  read submitted values for every descriptor
  │  UserReader.Account(tenant,subject) │  UserWriter.UpdateProfile(tenant, region, subject, input)
  │   → UserMetadata pre-fill (§4.3)    │    → AttributeSchema.Validate(tenant, subject, bag, input)
  │  render RegisterProfilePage         │       (loads + merges + enforces requiredness — §4.1)
  │   (no Fixed "Full name" row — §8 Q3) │    ├ fieldErrs ⇒ 422 + FormSummary + PRESERVED values
  │                                     │    ├ err ⇒ 500 (deny-closed — never accept)
  │                                     │  303 → nextRegistrationStep (§6.4a)
```

`AttributeSchema.Validate` is called **by** `UserWriter.UpdateProfile`, not by the handler — the
handler never holds a half-validated bag, and the write path cannot skip validation (D-E2). The
seam still exposes `Validate` so a caller that must validate *without* writing (an admin preview,
a future SCIM dry-run) has the same authority available.

### 6.4a Next-step helper — the A8 insertion point

`nextAfterProfile` remains the *terminal*
step (its meaning is unchanged: `authRequestID` present ⇒ the existing `032c` finalize path;
absent ⇒ `/account`, the session already existing). A8 inserts itself **in front of** it via a
two-line wrapper, so no caller can forget it.

**Signatures (§11 C37 — the drafted `(deps Deps) string` cannot be built).** Both are `*handler`
methods that **write the response themselves** and report whether a 303 went out. That is C21's
rule made structural: on `false` the terminal error page has already been written with the right
status, so no caller can follow a `Location` after a fault, and Q13's `ErrAuthRequestNotFound ⇒
terminal 404` needs no second return value.

```go
// nextRegistrationStep issues A7's 303: A8 first when passkeys are enabled
// (§8 Q2 follow-up), otherwise the terminal nextAfterProfile.
func (h *handler) nextRegistrationStep(w http.ResponseWriter, r *http.Request) bool {
	if h.deps.Passkeys.Enabled {
		http.Redirect(w, r, publicPath(r, "/register/passkey", r.URL.RawQuery), http.StatusSeeOther)
		return true
	}
	return h.nextAfterProfile(w, r)
}

// nextAfterProfile issues the terminal exit: authRequestID present ⇒ write the
// Q13 sign-in proof, END session #1 (Q8), 303 → /consent; absent ⇒ 303 →
// /account. Any failure writes the terminal error page here (404 for the
// consumed-row guard, 500 otherwise) and returns false.
func (h *handler) nextAfterProfile(w http.ResponseWriter, r *http.Request) bool
```

Both A7 exits use `nextRegistrationStep` — the `len==0` skip **and** the successful submit — so a
zero-attribute tenant still reaches A8 (`021b` §A7's *"skip A7 entirely"* skips **A7**, not the
rest of the machine). A8 hands off to `nextAfterProfile` unchanged. With passkeys disabled the
wrapper collapses to today's behaviour exactly. A8 needs **no new seam**: it renders static copy
and drives the already-mounted `/webauthn/registration/*` endpoints with the session A6
established.

---

## 7. Defaults, configuration, deny-closed posture

| Item | Value |
| --- | --- |
| `authn.login.require_verified_identifier` | **default `false`** (D-E5, `032a` §8 Q1). `tenantconfig.Policy{Key, Default: false, Decode: DecodeBool, Validate: validateBool}` in the new `flows.RegisterConfig`, chained from `authn.RegisterConfig` (`authn.go:49-57`) beside `token`/`webauthn`/`mfa`. Registered here because D-E5 makes this slice the flag's first *producer*. **Enforcement** (the login gate that *consumes* it) is **not in this set** — `032ec` records why it was not built there (`032ec` §14 C5) and the index's *Out of scope* table now owns the carry-forward, naming a follow-up login-gate slice. This slice only registers and documents the key (default `false`, so nothing behaves differently). |
| Registration limiter | `ratelimit.NewRateLimiter(registerRateLimit, registerRateWindow)` — constants `10 / 5 * time.Minute`, mirroring `loginRateLimit`; key `tenant‖identifier`. |
| A6 password minimum | **not enforced in authn** — `tenants.password_policy` inside the directory, evaluated **twice** (§8 Q17 = A): first as §5 **step 1a**'s read-only `CheckPasswordPolicyTx` verdict, *before any account-existence signal*, then again inside `SetPasswordTx` (default 15/64 + deny-list). A policy failure surfaces as a `FieldError` on `/password` via the existing `mapPasswordErr` vocabulary — on **both** evaluations, so a weak password answers 422 whether or not the address is taken. **Applies only when a password was submitted** (§5 step 6's guard): the `method=passkey` branch submits none and is never evaluated against it. |
| `Fields` failure | terminal 500 — never an empty form (§4.1), **except `contract.ErrNoActiveSchema` ⇒ empty list** (§8 Q14 = A: "no version published" is unconfigured, not broken — `httpapi/attrs.go:67-73` already calls it 422). A6's GET therefore still preflights for real faults *before* `CreateSelf`. |
| `Validate` infrastructure failure | reject the submission — never fall back to accepting (§4.1). |
| Unknown `method` value on A6 | reject with `FieldError /method` — never default silently. |
| `method` on A6 (**§8 Q15 = A**) | **authoritative, checked before any write**: `passkey` ⇒ `password`/`confirm` forced to `""` (a password smuggled into a passkey signup's body is ignored, never stored); `password` ⇒ `password == ""` ⇒ `FieldError /password` *"must not be empty"* (the admin path has no required-password copy of its own — `mapPasswordErr` only carries the policy errors), then `password != confirm` ⇒ `FieldError /password_confirm`. Fixed order **method → presence → equality**, so an unknown method never reports a password problem. |
| Missing session on A7 | 302 `/register` (the flow restarts), never a 500 and never an unauthenticated write. |
| A6 `passkey` option availability (**§8 Q20 = A**) | rendered **only when `PasskeyDeps.Enabled`** is true (`021b` §A6 *"shown first when available"*; the flag mirrors `deriver.Enabled()` per C31 — false in a path-issuer deployment unless `AUTHN_WEBAUTHN_DEV_RPID` + `AUTHN_INSECURE`). `a6Values.method` defaults to `password`, so `MethodGroup.Value` always names a rendered option. What the POST *accepts* is unchanged (Q15 still forces `password`/`confirm` to `""` for a hand-crafted `method=passkey`). This is the deny-closed half of the zero-credential lockout: A6 must never offer a choice that `nextRegistrationStep` will later refuse to fulfil. |
| PII | `user_metadata` values are **not** written to audit (metadata-only payload, `support.go:90`); the password appears in no log, error or audit row. |

**Read/write validation symmetry (P5 — the explicit decision `032a` §8 Q3 leaves open).**
Validation runs on the **write path only**. `UserReader.Account` (B1's posture strip, B4's
identifier list) and `AttributeSchema.Fields` (what to render) return stored rows **as they are**,
without re-running `Validate` — a row that predates a stricter schema, or that an admin wrote
directly through `internal/users`, is shown to the user rather than silently swallowed. Reads are
therefore *permissive*, writes are *strict*, and the asymmetry is deliberate: hiding a value the
user legitimately owns because it no longer satisfies today's rules would be a silent data loss,
whereas accepting it on the next write would be a security hole. The two failure directions are
handled by the rows above — `Fields` failing ⇒ terminal 500 (never an empty form), except the
`ErrNoActiveSchema` sentinel ⇒ empty list (§8 Q14 = A) — and `Validate` failing ⇒ reject (never
accept).

---

## 8. Open questions for the user at review

| # | Question | Recommended | Source |
| 

 | 

 | 

 | 

 |
| **Q1** ✅ **answered 2026-11-11** | `AttributeSchema.Fields` — include `writable_by=admin` attributes (greyed) or omit them? **A third option was requested: both a readonly and a hidden state, configurational.** | **A — derive both modes from the schema's own two axes; no new key, no migration.** `readable_by=self` + `writable_by=self` ⇒ **editable** · `readable_by=self` + `writable_by=admin\|none` ⇒ **readonly** (rendered, disabled, *"Managed by your administrator"*) · `readable_by=admin\|none` ⇒ **hidden** (not returned at all, **value included** — `AccountProfile.UserMetadata` filters to `readable_by == self`). Evidence: `attributeschema/compile.go:141` (`writable_by` ∈ self/admin/none), `:148` (same for `readable_by`), `:139` (`readable_by` defaults to `writable_by` — Keycloak *edit implies view*), `:136` (`writable_by` defaults to **admin**, so a silent schema renders nothing to self-service). **Supersedes research F3.2**'s *"render only `writable_by == self`"* — that rule had no readonly state at all. Known consequence: an explicit `readable_by:self, writable_by:admin` (the *"the admin set this"* case) is now **visible read-only** where F3.2 would have hidden it; a schema that leaves `readable_by` at its default keeps the old hidden behaviour. | index O4 · `021b` §A7 · research F3.2 |
| **Q2** ✅ **answered 2026-11-11** (two parts) | A6's auth-method radio: does "Use a passkey" jump straight to `032c`'s WebAuthn ceremony, or is the radio deferred? **Follow-up: where does the ceremony sit, given PRG?** | **Part 1 = A — render both; passkey-only signup is real.** `method=passkey` omits the password fields, `CreateSelf` skips `SetPasswordTx` when `Password == ""` (guard mirrors `httpapi/users.go:83`), session established, flow continues. **Part 2 = A — build A8 `/register/passkey`.** The ceremony cannot run on A6 (`webauthn/flows.go:69` needs a session; `handler.go:157-160` are POST APIs, no redirect; PRG forbids running it from the submitting form), and `021b:316` places it **after** A7 — so A8 is added as the missing sibling of `/register/mfa` + `/register/backup-codes` (`flows/signin.go:319-329`). **Scope addition, accepted:** A8 was absent from the scope list and `021b`'s header assigns it to M2.3 (closed without it); it is now in scope (index §1). Known cost — the zero-credential window — is accepted with A11 as its mitigation, so A8's `Skip` stays unconditional and **no credential-counting seam is added**. Supersedes the draft's *"then back to A7"* (unimplementable under PRG) and research F3.2's assumption that no enrolment stage was needed. | `021b` §A6 · `021b` §A8 · `021b:316` · `webauthn/flows.go:69` |
| **Q3** ✅ **answered 2026-11-11** | Should A6 collect `Name` (the wireframe draws **email only**)? | **A — yes, A6 collects `Name` (required).** Three codebase facts overrule the drawn placement: (1) `name` is in `reservedNames` (`attributeschema/compile.go:25` — *"fixed column-backed fields … never redeclarable"*), so it **cannot** be a schema attribute and A7's `Fields` can never produce it; (2) §A7's own empty-state says *"schema compiled to zero attributes → skip A7 entirely"* — a required identity field cannot safely live on a step that may not render; (3) §5 step 1 already validates `name != ""` for **both** paths, so the drafted `RegisterPage` (no name field) would 422 on every submission. `RegisterPage` gains `NameField`; `CreateUserSelfRequest.Name` already exists and `createTx` already writes it ⇒ **no seam change, no signature change**. **Two recorded wireframe deviations:** `021b` §A6 gains a field (against its *"minimum viable sign-up"* rationale), and `021b` §A7's `* Full name ← required first` is **dropped** (superseded by A6 — collected once, not twice). Consequence fixed: `users.name` was `''` for every self-registered user (`000002:11` NOT NULL no default, `InsertUser` writes `u.Name` directly, nothing ever updates it), leaving `AccountProfile.Name` and B1's identity line (`032ec:314`) empty. | `021b` §A6 · `021b` §A7 · `attributeschema/compile.go:25` · `000002:11` · `store.go:66` |
| **Q4** ✅ **answered 2026-11-11** (downstream of Q5) | On `ErrEmailTaken`, do we still create a session **row**? | **No.** Only the success branch ever writes a session row; the duplicate sets the *same* cookie for an id with no row behind it, so §6.4's existing `Resolve → nil ⇒ 302 /register` treats it exactly like an expired session and it can never authenticate anyone. Recorded as the corollary of **Q5 A** rather than a separate decision — the two are one choice (cookie uniform, row not). | D-E6 · Q5 |
| **Q5** ✅ **answered 2026-11-11** | **D-E6 (uniform duplicate response) and D-E7/Q8 (auto sign-in at A6) pull against each other.** §6.3's diagram answers `ErrEmailTaken` with `UNIFORM 200 page` + the *"Check your email…"* copy, but the success branch answers `303 → /register/profile` **with a `Set-Cookie`** — different status, different copy, different `Location`, different headers — while the paragraph immediately below it demands *"same copy, same status, same timing as success."* The contradiction is structural: Q5 activates immediately with no email step, so a duplicate has no session to be sent onward with. The identical conflict exists at `032ec` §9.2 (B4: `ErrIdentifierTaken` ⇒ `200` + hedge, success ⇒ `303 ?pending=`), which §9.4 also calls uniform. | **A — make the POST response uniform and let the difference appear only downstream.** Both branches answer the **same status, same `Location` and the same body**, with the already-specified decoy argon2 (A6) and a decoy code-issue (B4) equalising timing, no 409 and no field error; on A6 both branches set the session cookie (the duplicate's id resolves to nothing, exactly like an expired session), on B4 both redirect to `?pending=` and the *taken* branch notifies the **address owner** with an "already in use" message instead of a confirmation link. An attacker making one request learns nothing; a redirect-following attacker still can, which is the honest boundary of any no-email-step design. **B — narrow D-E6** to *"no 409, no field error, equalised timing"* and record the status/copy/destination split as a deviation: smallest diff, but a single-request oracle survives on both the unauthenticated registration endpoint and the authenticated identifier endpoint (both rate-limited, but rate limits slow an attacker, they do not blind one). — **Chosen: A.** Consequences applied: §6.3's `UNIFORM 200 page` and the *"Check your email…"* **hedge copy are dropped from A6 entirely** (there is no email step to hedge toward), replaced by the identical 303 + cookie on both branches; §6.3's timing rule and the honest boundary are written out in *"Uniformity discipline"*; **U10 is finalised** (cookie on both, row on success only) and **I3** strengthened to assert status/Location equality; the answer is mirrored into `032ec` §9.2/§9.4 (B4) and its **U13**. | D-E6 · D-E7 · §6.3 · `032ec` §9.2/§9.4 |
| **Q6** ✅ **answered 2026-11-12** *(build-time gap, §3 omitted it)* | **A6 must write a session ROW (§6.3, U10/I3) but `flows` has no seam that can create one.** `flows.Deps.Sessions` is a `SessionResolver` = `Resolve`/`Reauthenticate`/`EndSession` only (`interfaces.go:164-168`), `flows` holds no `pgxpool`, and §3's `interfaces.go` row lists only `Attrs`/`Users`/`RegisterLimiter`. The only creators in the repo are `opstorage.SetAuthRequestAuthorized` (`opstorage/authrequest.go:322` — needs a live auth-request row) and `saml.SessionCreator` (`saml/handlers.go:56-60`, added for exactly this reason: *"no auth request to complete"*). | **A — add a narrow `SessionCreator` seam to `flows.Deps` and give `*session.Store` a self-opening `Start(ctx, in)`** that mirrors the existing `EndSession` (`session/store.go:425` — opens its own tx, commits, returns). `authn.go` passes the `sessions` store it already constructs. **No `pgxpool` in `flows.Deps`, no change to `SessionResolver`**, so `DenyAllSessions` and every `033` fake/test stay untouched. Cost: one method on `session.Store`, not named in §3 ⇒ correction **C9**. | §6.3 · U10 · I3 · `saml/handlers.go:56-60` · `session/store.go:202` |
| **Q7** ✅ **answered 2026-11-12** *(build-time gap)* | **`directory.users` and `authn.sessions` are different data owners (STRUCTURE rule 2), so A6 runs TWO transactions.** §5 says the contract adapter *"opens its own `tenancy.Begin` and defers `Rollback`"*, and `session.Store.Create` takes an open `pgx.Tx` — the two rows cannot share one. §6.3 orders `CreateSelf` before *"set the session cookie"* but never says what happens when the second tx fails. | **A — `CreateSelf` first (commit), then `Start` the session (commit), then cookie + 303.** A session fault after the user committed ⇒ **terminal 500**, the account is already active with no session — recoverable by signing in at `/login`, and nothing partial or contradictory is visible. The reverse order is rejected: it can leave a live session row pointing at a subject that never got created. (Option C — swallow the fault and keep the uniform 303 — is rejected outright: A7 would 302 back to `/register`, the user re-submits, hits `ErrEmailTaken`, and loops forever with no exit.) | §5 · §6.3 · STRUCTURE rule 2 · `session/store.go:202` |
| **Q8** ✅ **answered 2026-11-12** *(build-time gap)* | **In an OIDC registration A6 mints session #1 (A7 is session-gated) and `finalize` mints #2 and overwrites the cookie — leaving #1 live with no cookie.** U14 sends `authRequestID` present ⇒ *"the `032c` finalize path"*; that path is `finalize` → `SetAuthRequestAuthorized` → `opstorage/authrequest.go:322 Sessions.Create`. Standalone registration has no such conflict (one session, clean). | **A — `nextAfterProfile(r)` ENDS session #1 before redirecting to `/consent`**, using `h.deps.Sessions.EndSession` which is already on `flows.Deps`. Safe because `consentGET` works purely off the auth request and never reads the cookie (`consent.go:37-59`); `finalize` then mints the one session that keeps the cookie. Cost: one `EndSession` write + its `authn.session.ended` audit. Result: exactly one live session and no phantom row in B8's list. (Option B — accept the orphan — leaves a *valid* session with no cookie; option C — gate A7 on the auth request — loops forever against §6.4's `Resolve → nil ⇒ 302 /register`.) | U14 · `consent.go:37-59` · `opstorage/authrequest.go:322` · `033` D21 |

| **Q9** ✅ **answered 2026-11-13** *(build-time gap)* | **§6.2 gives `RegisterPasskeyPage.Create` the behaviour `navigator.credentials.create()`, but the repo has no client-side WebAuthn code at all** (`grep navigator.credentials` hits only docs) and `webauthn/flows.go:157-163` exposes four POST JSON APIs no form can drive. `libs/ui/static/ui.js:1-5` forbids the obvious fix — *"there is NO inline JS anywhere"* — and shells own every `<script>` tag (`shell-bare.html:11-14`), so a one-page asset cannot be loaded without touching a shell. §3 lists **no** JS file. | **A — one `data-a-passkey-create` hook in `libs/ui/static/ui.js`.** That is the repo's established pattern (~10 `data-a-*` families already there, loaded on every shell with `defer`, `connect-src 'self'` permits the fetches): the button renders `Type:"button"` + `data-a-passkey-create` + `data-a-next`, the hook runs `fetch registration/begin` → base64url→ArrayBuffer → `navigator.credentials.create()` → `fetch registration/finish` → `location.href = data-a-next`. **No Trusted-Types sink is used** (`securityheaders.go:19-23` forbids `.innerHTML`/`eval`; `ui.js`'s own rule is text-via-`textContent`), and it never reads the response body as markup. Without JS the button is inert while **`Skip for now` still works** (a server-side form), so the page degrades instead of breaking — the `021b` §A8 offer survives, the ceremony needs the one exception the design never named. One file outside §3 ⇒ correction **C12**. (B — a new `passkey.js` + `assets.go` + a shell `<script>` — loads the ceremony on every auth page and touches three files instead of one; C — drop the Create button — leaves `021b` §A8's *primary* action unbuilt.) | §6.2 · §6.4a · `ui.js:1-5` · `securityheaders.go:19` · `shell-bare.html:11-14` · `webauthn/handler.go:157-163` |

| **Q10** ✅ **answered 2026-11-13** *(build-time gap)* | **§6.3/U8 demand "values preserved" on an A6 422, but the A6 twin U13 says "(except any secret-typed field)" — the two rules collide exactly on `password`/`confirm`.** §6.3 line is `FieldError(s) ⇒ 422 + FormSummary + values preserved` and **U8** reads *"both values preserved"* literally; **U13** excludes secrets, and `FieldDescriptor.Sensitive` (`contract/schema.go`) is the codebase’s own secret marker. | **A — preserve `email` + `name` + `method` only; re-render `password`/`confirm` EMPTY on every 422.** Secrets never round-trip into HTML (form-history/autofill/shoulder-surf) and A6 stops being the one surface in the repo that echoes a plaintext password back. Cost: two fields retyped after a validation failure. **U8 is amended** to *"FormSummary carries `/password_confirm`; email/name/method preserved; both password fields re-render empty"* — one assertion changed with its reason stated, and U13 now reads uniformly across A6 and A7. (B — echo them — satisfies U8 as written but contradicts U13, so one of the two tests must change either way; C — echo only on the mismatch class — is an arbitrary special case, harder to reason about and to test.) | §6.3 · U8 · U13 · `contract/schema.go` `Sensitive` |

| **Q11** ✅ **answered 2026-11-13** *(build-time gap)* | **§6.2/U1 say `kind: array` maps to "`a-select` multiple", but no such thing exists.** `libs/ui/components.go` `Select` is `{ID, Name, Options []SelectOption, Value string}` — a **single** `Value` — and `templates/components/form.html` emits `<select>` with no `multiple` attribute anywhere in the repo. Building it needs an `020b` change, while **§2 E8** and index `032e` §13 both state *"No `020b` amendment is required."* | **A — render `kind: array` as an `a-checkbox` set**: one `a-checkbox` per option, same `Options`/`Value` wiring, values submitted as repeated `name` values. Satisfies the **stronger, twice-stated** invariant (no `020b` amendment) with a partial that already exists (`components/form.html`), and checkboxes are honest about multi-value semantics rather than a single-select wearing a `multiple` costume. **U1 amended** to *"…boolean/enum/**array → `a-checkbox` set**"*. (B — amend `020b` with `Select.Multiple` — a real component + token change in a slice whose design twice forbids it; C — free-text comma-separated `a-input` — silently contradicts the schema’s option set, so the UI accepts what the server then rejects.) | §6.2 · §2 E8 · index §13 · U1 · `libs/ui/components.go` `Select` |

| **Q12** ✅ **answered 2026-11-13** *(build-time gap)* | **Nothing says what a registration-established session records as `AMR`/`AAL`/`ACR`.** `session.NewSession` takes all four from the caller (`session/store.go:84-96`), and the OIDC sign-in proof feeds `finalize`, which derives `acr` from `st.AAL` (`consent.go:141-147`) — so only `AMR` + `AAL` are ours to choose. Unlike every other session mint in the repo (`opstorage/authrequest.go:322` from a proven factor, SAML `["saml"]`, WebAuthn `["webauthn"]` + AAL2 at `webauthn/flows.go:524-528`), **registration proves no factor**: `method=password` *sets* a password but never enters it, `method=passkey` runs its ceremony later at A8 (or the user presses Skip — §8 Q2), and email verification is deferred (§8 Q5). | **A — AAL 1, `AMR = ["pwd"]` for `method=password` / `[]` for `method=passkey`, `ACR = urn:asmita:acr:pwd`.** *(vocabulary note `034b` §3.5, M2.7: the published ACR is now `urn:asmita:aal1` — same value, renamed; this row keeps the as-shipped spelling.)* Claims only what the server knows: A6 writes the password in the same tx as the account, so `["pwd"]` is a fact; for passkey-only the server cannot know at session time whether a passkey will ever exist (and C25 already refuses to trust the client-asserted `?created=1`), so it claims nothing. Consistent with `032d` Q4=A (ACR from achieved AAL). Also flips `primaryAMR`’s empty fallback from `"pwd"` to `""` (`opstorage/authrequest.go:376-381` — unreachable today: every current caller passes a non-empty `amr`) so an empty `amr` is never stamped `pwd`. Cost: an OIDC `id_token` from a passkey-only registration carries an empty `amr`, and B8 shows no factor for a passkey-only signup. (B — always name the credential (`["pwd"]`/`["webauthn"]`): B8 and `id_token.amr` read better, but a **Skip** would claim `webauthn` on an account with no credential. C — AAL 2 + `urn:asmita:acr:mfa` for passkey: mirrors `026c`, but no ceremony ran for this session, so it claims phishing-resistant strength it never verified — and claims it after a Skip too.) | §6.3 · §6.4a · `session/store.go:84-96` · `consent.go:141-147` · `webauthn/flows.go:524-528` · `032d` Q4 · `contract/session.go:31-32` |
| **Q13** ✅ **answered 2026-11-13** *(build-time gap)* | **§6.4a sends `authRequestID` to "the existing `032c` finalize path", but an OIDC registration cannot get there — two independent breaks.** (1) *No inbound link*: `021a` §A1 draws `New here? Create an account ← a-link → A6` and lists it in `Alternate[]`, yet a repo-wide grep for `"/register"` returns only `mount.go:109` and `handler.go:87` — A6 is reachable only by typing the URL, so `authRequestID` can never arrive there from the UI. (2) *The hand-off bounces*: `consent.go:51-55` deny-closes unless `st.Step == "consent" && st.Subject != ""` and otherwise redirects to `/login`; nothing in registration writes either — `SignInStep` has **no `Subject` field** (`opstorage/signin.go:56-64`) and only `SetSignInProof` (`signin.go:182-205`) sets `subject/amr/aal/auth_time/step` in one `UPDATE` (`RowsAffected == 0` ⇒ `ErrAuthRequestNotFound`). Net effect: the registrant is sent back to sign in **again** straight after the auto sign-in — contradicting §8 Q8 ("exactly one live session") and U14. | **A — two fixes, both in `032ea`.** *(1)* `LoginPage` gains `Alternate Link` + one line in `login.html` rendering `New here? Create an account` → `publicPath(r, "/register", r.URL.RawQuery)` — the already-approved `021a` §A1 drawing, and the exact mirror of `RegisterPage.Alternate` (register → login) that §6.2 already ships. *(2)* In `nextAfterProfile`, when `authRequestID` is present and **before** `EndSession`: `SignIn.SetSignInProof(..., SignInProof{Subject: <new subject>, Identifier: <email>, AMR: <Q12=A>, AAL: 1, AuthTime: now, NextStep: "consent"})` — the same primitive `verifyStep` uses after a successful password login (`signin.go:283-291`); `done` stays `false` so consent can still refuse; `RowsAffected == 0` ⇒ terminal 404 (the guard `/consent` itself uses through `loadSignIn`). `SignInProof` gains `Identifier *string` (nil ⇒ untouched, mirroring `RememberSession *bool` at `signin.go:63`) so A5’s `Signed in as …` names the registrant instead of rendering blank. Cost: one extra single-row `UPDATE` per OIDC registration, in its own tx exactly like `verifyStep`. (B — no attachment, redirect to `/login?authRequestID=…`: loses the A6→A7 auto sign-in and contradicts U14/Q8. C — call `SetAuthRequestAuthorized` from `nextAfterProfile`: one call, but grants tokens to a brand-new user **without the consent screen** — `needsConsent` is true for any client with no existing grant — and diverges from `032c`’s single finalize path, so consent could never refuse a registration.) | §6.4a · §8 Q8 · U14 · `consent.go:51-55` · `opstorage/signin.go:56-64,182-205` · `021a` §A1 · `032c` D25 |
| **Q14** ✅ **answered 2026-11-13** *(build-time gap — supersedes C29)* | **§6.3 puts `AttrSchema.Fields(tenant)` on A6's GET with `err ⇒ terminal 500`, but `Fields` errors for a tenant with no *published* schema — so self-registration would be a terminal 500 for every freshly-provisioned tenant.** `Fields` → `activeSchema` → `GetActiveTx` returns `ok=false` → `ErrNoActiveSchema` (`modules/directory/internal/users/readmodel.go:179-181`, sentinel `internal/users/service.go:34-36`), and that sentinel lives in `internal/users`, **not** `contract`, so `flows` cannot tell "not configured yet" from "the directory is broken". Nothing seeds a schema: `directory.EnsureTenant` (`provision.go:23-47`) inserts only the `tenants` row, and `cmd/asmita/authn.go:91` provisions the conformance tenant the same way. The repo already treats this sentinel as a *configuration* state, not a fault — `httpapi/attrs.go:67-73` maps it to **422 "no active attribute schema is published"** — and §6.4 already accepts an empty profile (`len==0 ⇒ 303`, skip A7); the only blocker is that "no version published" *errors* instead of returning `[]`. | **A — export the sentinel to `modules/directory/contract` and treat that one error as "nothing to collect".** `contract.ErrNoActiveSchema` is declared in `contract/schema.go` in the exact style of `contract.ErrEmailTaken` (`contract/userwriter.go:14` — the precedent for exporting a sentinel from `contract`), `users.ErrNoActiveSchema` becomes an alias of it so `errors.Is` keeps matching across `internal/users` and `internal/httpapi` with no call-site change, and `flows` maps **only** `errors.Is(err, contract.ErrNoActiveSchema)` to an empty `[]FieldDescriptor`. Every other `Fields` failure (pool down, compile failure, tenant lookup) still ⇒ terminal 500, so deny-closed is preserved for real faults and §4.1's *never an empty slice on failure* rule is untouched — "no version published" is not a failure, it is an unconfigured state. A6 renders immediately after provisioning; A7's existing `len==0 ⇒ 303` skips itself; A6's GET preflight still catches genuine faults **before** `CreateSelf`, so no half-created account. Cost: two small directory edits plus amendments to §6.3, §7 and C29. (B — implement §6.3 literally: no design change, but a fresh tenant cannot self-register at all until an admin publishes a schema, and the integration tests must seed one first.) | §6.3 · §7 · C29 · `users/readmodel.go:179-181` · `internal/users/service.go:34-36` · `httpapi/attrs.go:67-73` · `contract/schema.go` · `contract/userwriter.go:14` · `provision.go:23-47` |
| **Q15** ✅ **answered 2026-11-15** *(build-time gap)* | **`method=password` submitted with an empty `password`/`confirm` is never rejected — it silently produces an account with no credential.** §6.3 enumerates A6's POST checks as `password != confirm ⇒ /password_confirm` and unknown `method ⇒ /method`, and §5 step 6 guards with `if a.Password != ""` ("the passkey-only branch"). The two empties are *equal*, so the equality check passes, the guard skips the hash, `CreateSelf` returns success, and the browser answers `303 → /register/profile` exactly like a real success. The browser's native `required` blocks it in practice, but M2.5's *Done when* says "server-side validation as the only authority", so a hand-crafted POST reaches it — and `method` ends up cosmetic (it only rejects unknown values and picks which fields to re-render). | **A — `method` is authoritative; `password` never means "absent".** `method=passkey` ⇒ force `Password`/`Confirm` to `""` before validation, so a password smuggled in the body of a passkey signup is ignored rather than silently stored (the UI never offered it, so accepting it would write a credential the user did not choose). `method=password` ⇒ `password == ""` ⇒ **422 `/password "must not be empty"`** and `password != confirm` ⇒ 422 `/password_confirm` (both A6's own copy — `mapPasswordErr` in `users/service.go:445-454` only carries `ErrTooShort`/`ErrTooLong`/`ErrOnDenyList`, so there is no shared required-password string to reuse; see **C36**). Server-side stays the only authority, `method` stops being cosmetic, and a "Use a password" signup can never come back credential-less. Cost: one extra row in §5/§7 + one U-test; `createTx`'s `if a.Password != ""` guard becomes unreachable *from A6* but stays live for the admin/API path, where `CreateAdminTx` may still be handed an empty password. (B — implement §5/§6.3 literally: no amendment, but the crafted POST above still answers success with no credential, leaving the browser's `required` as the only gate.) | §6.3 · §5 step 6 · §7 · **C36** · `users/service.go:173-177` · `users/service.go:445-454` |
| **Q16** ✅ **answered 2026-11-15** *(build-time gap — supersedes Q11's "a-checkbox set" for `array`)* | **§6.2/U1 say `kind: array` renders as an `a-checkbox` set, but every `array` attribute compiles with an EMPTY option list, so the set has nothing in it.** `compile.go:280-282` rejects `rules.enum` unless `isStringKind(kind)`, and `isStringKind` (`compile.go:210-216`) is only `string\|email\|phone\|uri\|enum` — so a spec carrying `kind:"array"` **and** `rules.enum` fails to compile, `FieldDescriptor.Enum` for `array` is always `nil`, and the checkbox set renders zero controls (a `required` one could then never be satisfied). `010` §3.2 confirms `array` is a *free-form* string list governed only by `max_items`/`unique_items`/element `max_length`, and `validate.go:146-166` checks exactly those — never enum membership. `libs/ui` has no multi-value input at all (`Select.Value` is one `string`; `form.html` has no `multiple`; `020b` is off-limits per §2 E8). | **A — render `array` as an `a-textarea`, one value per line.** Lines are split, trimmed and empties dropped into `[]string` → JSON array; an all-empty submission encodes `null` (C33's only clear/required mechanism); `max_items`/`unique_items`/element `max_length` stay the directory validator's job, so nothing moves across the boundary. It is the only existing component that can hold several free-text values, it needs no `020b` amendment, no new JS and no directory change, and it is honest about the data — Q11's objection to free-text (*"silently contradicts the schema's option set"*) does not apply because `array` **has** no option set. Cost: **U1 amended** again (`array` → `a-textarea`, not `a-checkbox` set) and one correction row (**C41**); `a-textarea`'s own `<label>` is visually hidden and carries `.Name`, but `a-field`'s visible label precedes it in DOM order, so the accessible name still contains the visible text (WCAG 2.5.3). (B — checkbox set over `Enum` with a textarea fallback: satisfies Q11's wording but the checkbox branch is unreachable for every schema `compile` accepts — dead code under rule 6. C — allow `rules.enum` on `array`: makes Q11 literally true but is an M1.3 schema-semantics change inside a slice that ships no migration and was grilled as directory-read-only.) | §6.2 · U1 · Q11 · `compile.go:210-216,280-282` · `validate.go:146-166` · `010` §3.2 |
| **Q17** ✅ **answered 2026-11-15** *(build-time gap — an enumeration oracle in §5's own step order)* | **The password-policy verdict runs AFTER the account-existence check, so one weak-password POST distinguishes a taken address (uniform 303) from a free one (422 `/password`).** §5's verbatim order is `3. FindActiveUserByEmail → ErrEmailTaken` … `6. if a.Password != "" → SetPasswordTx` (policy ⇒ `FieldError /password`), and §7 confirms A6 never checks policy itself (*"not enforced in authn"*). `directory.users.email` has no unique constraint (`000002:6`), so the *only* duplicate signals are step 3 and step 5's `identifiers_unique` 23505 — both before step 6. `SetPasswordTx` (`credentials/store.go:49-64`) needs `userID`, so it cannot simply be hoisted above `InsertUser`. `method=passkey` is unaffected (step 6 is skipped on both branches), but `method=password` with a short password answers **303 when taken, 422 when free** — precisely the single-request oracle D-E6 and Q5 A forbid, and E7's 10/5-min rate limit only slows a probe, it does not blind it. | **A — hoist the policy verdict into `createTx` as step 1a.** A new read-only `credentials.Store.CheckPasswordPolicyTx(ctx, tx, tenantID, plaintext)` (read + `Parse` + `Validate`, no write) runs before *every* existence signal, so **for a fixed submission the response shape no longer varies with existence**: an input/policy problem 422s whatever the address, a valid submission 303s whatever the address. `SetPasswordTx` keeps its own check (it is also `users.SetPassword`'s and `credentials.Store.SetPassword`'s only enforcement) but both share ONE private read+parse+validate helper. **Directory-only — no new cross-module seam**, §5 gains one step, §6.3's decoy and **U11** stay valid (the duplicate still exits at step 3 with 0 argon2 → decoy = 1; success hashes at step 6 = 1; passkey success 0 → decoy = 1). Costs: two extra cheap `SELECT password_policy` on a password-bearing create (no argon2), and the **admin** path's precedence changes — weak password *plus* taken address now answers 422 `/password` instead of 409 (no `httpapi` test asserts the old order). **I19 added.** (B — reorder `createTx` to hash before the conflict check: no new method, but duplicates then pay insert + argon2 inside `createTx`, §5's "step 3 is the cheap exit / step 5 is the arbiter" narrative is rewritten, and U11's decoy rule changes too — a far larger diff to an already-green spine. C — a new `contract.PasswordPolicyChecker` seam called by A6: leaves `createTx` untouched but adds a fourth cross-module contract in a grilled seam set. D — accept the oracle: rejected.) | §5 step 1a · §6.3 · §7 · D-E6 · Q5 A · `users/service.go` `createTx` · `credentials/store.go:49-64` · `000002:6` |
| **Q18** ✅ **answered 2026-11-15** *(build-time gap — A7's 422 heading was never pinned)* | **`RegisterProfilePage.Summary.Heading` has no value anywhere in the design set, and it cannot be left empty.** §6.2 declares the field as a bare `FormSummary` and §6.4 says only *"422 + FormSummary + PRESERVED values"*; `021b` §A7 *States* specifies the *slot* (*"page summary"*) with no copy (`grep "couldn't" 021b` ⇒ nothing); and **C36** already proved the constraint for A6 — `{{define "a-form-summary"}}` renders `<h2>` unconditionally, so an empty heading is an axe *"empty heading"* violation, which is exactly why `renderA2` carries *"We couldn't sign you in"*. | **A — `"We couldn't save your details"`.** Completes the established family by analogy: A1/A2 *"We couldn't sign you in"* → A6 *"We couldn't create your account"* → A7 *"We couldn't save your details"*. Matches A7's job (persisting the attribute bag), keeps the pattern consistent for a screen-reader user moving through the three registration steps, and needs no `021b` amendment (the wireframe owns the slot, not the string). *(B — reuse A6's `"We couldn't create your account"`: smallest diff, but factually false — A7 fails **after** the account already exists and is active. C — `"Check your details and try again"`: accurate, but breaks the family pattern every other auth failure uses.)* | §6.2 · §6.4 · `021b` §A7 *States* · C36 · `forms.html` `a-form-summary` |
| **Q19** ✅ **answered 2026-11-15** *(build-time gap — A8's exit button has no label)* | **`RegisterPasskeyPage.Continue` is a `Button` with no label anywhere.** §6.2 declares `Continue Button // the confirmation state's only exit (021b §A8 Q6)` — a type, no copy — and **C34** created the field by converting the drafted `Next Link` into a `Button` without naming its label. `021b` §A8 draws the confirmation state (`✓ Passkey created …`) with **no button at all**; `register-passkey.html:8` renders `{{template "a-button" .Data.Continue}}`, so an empty `Label` is an axe *empty button* violation. | **A — `"Continue"`.** Mirrors A7's own `Submit: "Continue"` (`021b` §A7 *Form{submit:"Continue"}*), so the wizard reads *Create account → Continue → Continue* and the last step uses the same verb as the one before it; it also describes what the click does (advance) without claiming an outcome. *(B — `"Finish"`: overclaims on the OIDC branch, where `nextAfterProfile` lands on `/consent`, not on the end — the same kind of claim `Q12 = A` refused to make. C — `"Go to my account"`: wrong on the OIDC branch, and duplicates navigation the server owns.)* | §6.2 · §6.4a · C34 · `021b` §A8 · `register-passkey.html:8` |
| **Q20** ✅ **answered 2026-11-15** *(build-time gap — A6 could offer a dead-end choice)* | **Should A6's `Use a passkey` radio be shown when WebAuthn is unservable for this deployment?** §6.2 pins `MethodGroup RadioGroup // "passkey" | "password" — ALWAYS a non-passkey path exists (021b §A6)` with **no conditional on the passkey option**, and the quoted rationale is about **password** always existing, not about passkey always existing. But `021b` §A6 draws it *"Use a passkey ← recommended / **shown first when available**"* — availability is part of the wireframe. **C31** already made `PasskeyDeps.Enabled` mirror `deriver.Enabled()`, and `webauthn/tenant.go:111-116` shows `Enabled()==false` is the **normal** state for a path-issuer deployment (false unless `AUTHN_WEBAUTHN_DEV_RPID` + `AUTHN_INSECURE`), where `mount.go` mounts no `/webauthn/` at all. **Failure mode if offered unconditionally:** user picks *Use a passkey* → Q15 forces `password`/`confirm` to `""` → no credential row (Q2) → A7 → `nextRegistrationStep` sees `Enabled==false` and skips A8 → `/account` with **neither password nor passkey**, locked out until `032eb`'s A11 recovery, with no error anywhere. | **A — gate the `passkey` option on `Passkeys.Enabled`.** Render it only when `Enabled` is true; `Value` defaults to `password` either way, so a path-mode deployment renders exactly one choice (matching `021b`'s *shown first when available*) while a subdomain/dev deployment renders both. It honours `021b`'s own words, reuses the seam **C31** built for exactly this kind of gating (`nextRegistrationStep` already gates A8 on it), and makes the zero-credential lockout *unreachable* rather than merely accepted. **U19 amended** in the same change. Q15's `method=passkey` handling is untouched — a hand-crafted body is still forced to `""`. *(B — always render both, exactly as §6.2 is written: no code branch, but it ships a choice that dead-ends into a locked account on every path-mode deployment, and C31's flag would then gate only A8 (the recovery) while A6 (the promise) stays open — the two halves of the same feature disagree. C — always render both and make A8 mandatory when `Enabled==false`: rejected, `021b` §A8 says **Offer (never force)**, Q2's record made `Skip` **unconditional** and forbade a credential-counting seam, and A8's own `/webauthn/*` fetch 404s in path mode — forcing a step that cannot work.)* | §6.2 · §7 · `021b` §A6 · C31 · Q15 · Q2 · `webauthn/tenant.go:111-116` |

---

## 9. Test plan (enumerated)

### Unit (`modules/authn/internal/flows/register_test.go`)

| id | Assertion |
| --- | --- |
| **U1** *(amended twice — §8 Q11 = A, §8 Q16 = A)* | `descriptorField` maps every `Kind` to the right partial + input type (string/email/phone/number/date/uri/boolean/enum); **`array` maps to an `a-textarea`, one value per line** (§8 Q16 = A — `array` has no option set, so a checkbox set would render empty; Q11's `a-select multiple` never existed). |
| **U2** | `enum` with ≤4 options renders `a-radio-group`, >4 renders `a-select`. |
| **U3** | `ReadOnly` renders static text — **no `disabled` attribute in the output** (021b §A7). |
| **U4** | `Sensitive` appends `Description` as the field hint. |
| **U5** | Ordering is required → optional → sensitive (stable within each group, declaration order preserved). |
| **U6** | Empty schema ⇒ `profileGET` 303s and **never renders** `register-profile.html`. |
| **U7** *(amended — §8 Q14 = A)* | `Fields` returning any error **other than** `contract.ErrNoActiveSchema` ⇒ terminal 500, not an empty form. (The sentinel is U21.) |
| **U8** *(amended — §8 Q10 = A)* | A6 with `password != confirm` ⇒ 422, `FormSummary` carries `/password_confirm`, `email`/`name`/`method` preserved, and **both password fields re-render empty** (secrets never round-trip — U13’s rule). |
| **U9** | A6 with an unknown `method` ⇒ 422 `/method`, never silently defaults. |
| **U10** *(final — §8 Q5 = A)* | `ErrEmailTaken` ⇒ **identical to success** on all three observable axes: status `303`, `Location: /register/profile`, empty body, plus a `Set-Cookie` of the same shape. Assert **the cookie is set on both branches** and **the session row exists on the success branch only** (§8 Q4). No 200, no hedge copy, no field error. |
| **U11** | Uniform timing: success and duplicate branches both run one argon2 (`dummyRuns` counter, mirroring `loginverify` I9/I10). |
| **U12** | A7 with no session ⇒ 302 `/register`, never 500. |
| **U13** | A7 preserves submitted values on `fieldErrs` (except any secret-typed field). |
| **U14** | `authRequestID` present ⇒ next step is the `032c` finalize path; absent ⇒ `/account`. |
| **U15** | `RegisterLimiter` is a **separate** instance: exhausting it does not affect `LoginLimiter`. |
| **U16** | A6 success sets the session cookie with `Secure = !Insecure` (033 D1 matrix). |
| **U17** | `contract.FieldError` JSON marshals byte-identically to `httpapi.FieldError`. |
| **U18** | `CreateUserSelfRequest` has **no** `app_metadata` field — reflection assertion so a future field addition fails the test. |
| **U19** | `method=passkey` ⇒ neither password field is rendered **and** the POST body carries no `password` key; `method=password` ⇒ both rendered; unknown `method` ⇒ 422 `/method` (never a silent default — §7). **(Amended, §8 Q20 = A.)** Assert the option set as well: `Passkeys.Enabled == true` ⇒ the `passkey` option is rendered first; `Passkeys.Enabled == false` ⇒ it is **absent** and `MethodGroup.Value` is `password`, so no deployment can offer a choice that leads to a zero-credential account. Q15's handling of a hand-crafted `method=passkey` body is unchanged. |
| **U20** | `RegisterPage` renders `NameField` and `RegisterProfilePage` does **not** (§8 Q3 — no fixed Full-name row on A7); an empty `name` on A6 ⇒ 422 `/name "must not be empty"`, matching the admin path. |
| **U21** *(added — §8 Q14 = A)* | `Fields` returning `contract.ErrNoActiveSchema` ⇒ an **empty** field list, A6 renders and A7 skips (`len==0 ⇒ 303`) — while any *other* error still ⇒ terminal 500 (U7 unchanged). Asserted with `errors.Is`, never `err == nil`. |
| **U22** *(added — §8 Q15 = A)* | Fixed order **method → presence → equality**: unknown `method` ⇒ 422 `/method` and **no** password verdict is reached; `method=password` + `password=""` ⇒ **422 `/password "must not be empty"`** with **no** `CreateSelf` call; `method=passkey` with a non-empty `password` **and** a differing `confirm` ⇒ **no 422 at all** (both are forced to `""` before the equality check) and `CreateSelf` receives `Password == ""`. |
| **U23** *(added — §11 C40)* | The self-wrapping sentinel: rows with an **empty** `Label` (enum ≤4, boolean, array, `ReadOnly`) render their `Body` alone — no `a-field` `<label for>` wraps a fieldset, a checkbox's own label or the read-only static block — while `string`/`email`/enum>4 rows are `a-field`-wrapped with a visible `<label for>`. |
| **U24** *(added — §11 C33/C38/C41)* | Value encoding per `Kind`: a blank text/number/date/enum input ⇒ **`null`** (never `""` — `""` would satisfy `required`); `array` lines split/trimmed/empties dropped ⇒ `["a","b"]`, all-blank ⇒ `null`; `boolean` ⇒ bare `true`/`false`; a `ReadOnly` descriptor ⇒ key omitted. |

### Integration (`register_integration_test.go`, `//go:build integration`)

| id | Assertion |
| --- | --- |
| **I1** | A6 → A7 → session established → `/register/profile` reachable; the account row is `status='active'`. |
| **I2** | Identifiers row for the self-registered email has **`verified = false`** (D-E5). |
| **I3** | Duplicate A6 ⇒ no second user row and **no session row**, `ErrEmailTaken` path taken (assert via row count), and the HTTP response is **byte-identical to the success branch's** except for the session id inside `Set-Cookie` — same status, same `Location`, same body (§8 Q5 A). |
| **I4** | A7 with an invalid value against the active schema ⇒ 422 with the exact `Pointer`, and **`user_metadata` unchanged** (nothing committed). |
| **I5** | A7 valid ⇒ `user_metadata` contains exactly the accepted merge; a required attribute left blank ⇒ rejected with `/field` named. |
| **I6** | One tx proof: inject a failure at step 6 (`SetPasswordTx`) and assert **zero** rows in `users`, `identifiers`, `credentials`, outbox and audit. |
| **I7** | `recordMutation` wrote exactly one outbox row and one audit row sharing one `event_id`, payload metadata-only (no email/name values). |
| **I8** | Two concurrent A6 posts for the same address ⇒ **exactly one `directory.users` row** (the loser's tx rolls back, duplicate row and all) **and** the loser receives the uniform response, not a 500 — arbitration by `identifiers_unique` on `(tenant_id, 'email', normalized_value)` (`directory/migrations/000004_credentials.up.sql:50`), asserted by injecting the `23505` at step 5 as well as by the real race. A bare `users.email` assertion would pass vacuously, because that column has no constraint (§5). |
| **I9** | A password below `tenants.password_policy` ⇒ rejected with the policy's own reason, no row written. |
| **I10** | `UpdateProfile` never reads or writes `app_metadata` (assert the column is untouched after B2-style writes). |
| **I11** | `require_verified_identifier=false` (default) ⇒ an unverified identifier still resolves through `IdentifierResolver` (D-E5 consumer behaviour, registered here). |
| **I12** | A7 with a zero-attribute active schema ⇒ 303, and no profile write occurs. |
| **I13** | `UserReader.Account` returns the identity line (name/username/email/status/region), `PasswordSet` true only after a credential exists, and `UserMetadata` = the stored bag; an unknown or disabled subject ⇒ `ErrUserNotFound`, never a zero-valued profile. |
| **I14** | Dropping a required attribute in A7 ⇒ rejected with that field named (requiredness is evaluated on the **merged** bag — index O5), and `user_metadata` is unchanged. |
| **I15** | Passkey-only A6 ⇒ a `directory.users` row exists with `status='active'` and an email identifier at `verified=false`, **zero rows in `directory.credentials`**, `AccountProfile.PasswordSet == false`, and the session is established — the passkey-only path commits the same tx shape as the password path minus step 6. |
| **I16** | A7 → `/register/passkey` (when `PasskeyDeps.Enabled`) → `Skip` → the **existing** next-step helper's destination; with passkeys disabled, A7 → that helper directly and `register-passkey.html` is never rendered. |
| **I17** *(added — §8 Q14 = A)* | A freshly-provisioned tenant with **no published attribute schema** (exactly what `directory.EnsureTenant` produces) completes A6 → A7 skips with a 303 → session established, and no attribute write is attempted. Proves registration does not depend on an admin publishing a schema first. |
| **I18** *(added — §8 Q16 = A)* | An `array` attribute submitted through A7's textarea round-trips: two non-blank lines land in `user_metadata` as `["a","b"]` in order, an all-blank resubmit leaves the key absent (`null`), and a `required` array left blank is rejected with that field named — `max_items` still enforced by the directory validator. |
| **I19** *(added — §8 Q17 = A)* | The oracle invariant, proven at the A6 boundary: a **weak** password against an address that is **already taken** answers **422 `/password` with the policy's own reason** (not the uniform 303), and the same weak password against a **free** address answers **the identical 422**; then a **policy-valid** password against the taken address answers the uniform 303 + `Set-Cookie` + `Location: /register/profile`. Three POSTs, two variables — the response never varies with existence for a fixed submission. |

### Migration replay

**N/A — this sub-design ships no migration.** Recorded so a later reader does not expect one.

---

## 10. Verify record

| Check | Command | Result | When |
| --- | --- | --- | --- |
| build + vet + lint + boundary + unit | `PATH="$PATH:$(go env GOPATH)/bin" make check` | **exit 0** — 37 packages `ok`, 0 `FAIL`, `0 issues` on every lint target (incl. the new `internal/users`) | 2026-11-17 |
| integration (DSN trio) | `make test-integration` | **exit 0** — 43 packages `ok`, 0 `FAIL` (incl. `cmd/asmita` = I1–I19 + `TestRegisterSeamsAreWired`) | 2026-11-17 |
| docs links | `make docs-links` | **ok — 484 links checked** (class L 193 / class C 291) | 2026-11-17 |
| M2.5 *Done when* proof | A6→A7 walk against a **live binary** on `127.0.0.1:8099` (tenant `acme`, `AUTHN_INSECURE=1`, published schema: `department` string required `min_length:3` + `employee_number` number `min:1 max:999999`) | **PASS**, full transcript below | 2026-11-17 |

**Live M2.5 walk (the milestone proof, production wiring, real Postgres/RLS):**

| Step | Result |
| --- | --- |
| `GET /t/acme/register` | `200` — A6 renders (no schema needed; Q14's empty-`Fields` path) |
| `POST /t/acme/register` (valid email/name/method=password/password+confirm) | `303` + `Location: /t/acme/register/profile` + `Set-Cookie: asmita_session=…` (one session row, `authn.session.created` audited) |
| `GET /t/acme/register/profile` | `200` — **the form is built from the published schema**: `Department` (required marker) + `Employee number` |
| `POST /t/acme/register/profile` with `department=ab` + `employee_number=abc` | `422` — summary heading *“We couldn't save your details”*, both **`department`** and **`employee_number`** named in the rendered errors, **nothing written** |
| `POST /t/acme/register/profile` with `department=Platform` + `employee_number=4242` | `303` → `Location: /t/acme/account` |
| `directory.users.user_metadata` read-back | `{"department": "Platform", "employee_number": 4242}` — the number is a **JSON number**, i.e. C33's `Kind` encoding applied |
| `directory.identifiers` read-back | `email | walk-…@example.com | verified=false` — D-E5/Q5: immediate activation, unverified identifier |
| `audit.audit_log` read-back | `user.create` / `user.update` / `authn.session.created`, payload **metadata-only** (`{"action","resource_id","resource_type"}` and `{}` for the session) — no attribute values, no token material |

The walk also confirmed the two failure-order invariants: the schema read happens on A6's GET
*and* A7's GET (a directory fault would 500 before the account exists), and a rejected A7 POST
leaves the previously committed `user_metadata` untouched (the first read-back row for the
earlier partial run stayed `{}`).

## 11. Corrections & deviations

| # | Item | Disposition |
| --- | --- | --- |
| **C1** | **`AttributeSchema.Validate` takes `(ctx, tenantID, subject, bag, input)` and loads + merges the current bag itself** — drafted as `(…, existing, input)`, corrected before review | Corrected in §4.1. The merge rule lives in one place (the directory), so a caller never has to fetch `user_metadata` to validate against it, and `requiredness` is evaluated on the **merged** result (index O5). |
| **C2** | **`contract.UserReader` was added** — A7's GET needs current `user_metadata` and no reader for it exists (`UserResolver` returns only a subject id, `contract/resolver.go:23-31`) | Added as §4.3 + `contract/userreader.go`. One reader serves A7 pre-fill, B1's identity line and B2's editable bag. |
| **C3** | **`AccountProfile` gains `Identifiers []IdentifierRow`** — B4's list needs it and no other reader carries identifiers | Applied to §4.3 in the same change; requested by `032ec` §9.1 / C3 and recorded here. |
| **C4** | **A7/B2 POST call `UserWriter.UpdateProfile`, not `AttributeSchema.Validate` directly** — drafted data flow had the handler calling `Validate` then `UpdateProfile` | Corrected in §6.4: `UpdateProfile` delegates to `Validate` internally, so the handler never holds a half-validated bag and the write path cannot skip validation (D-E2). `Validate` stays on the seam for validate-without-write callers (admin preview, SCIM dry-run). |
| **C5** | **Three `directory/contract` methods beyond this doc** — `AddIdentifier`/`ApplyIdentifierChange` (B4, `032ec`) and `Deactivate` (B10, `032ed`) | Deliberately **not** added here: each is written out in full by the sub-design that consumes it, so no reader cross-references. `032ea` owns the core surface (`AttributeSchema`, `UserWriter`, `UserReader`); the file `userwriter.go` is shared. Recorded in `032e` §3. |
| **C6** | **`contract.AttributeSchema.Validate` has no external caller in this slice** (self-grill P4 — a dead member on a cross-module seam) | **Kept, with a named consumer.** The *internal* validator is what `UpdateProfile` uses, so the exported method is not what the write path depends on; it exists for validate-**without**-write callers, and the first named one is **M4.4's SCIM dry-run** (`MILESTONES.md` Part 5 — *"dry-run writes nothing"*) plus the M5.1 admin attribute-schema preview. Not speculative: both are committed milestone rows, not imagined features. Revisit at M4.4 if neither has appeared. |
| **C7** | **§5 named a partial unique index on `directory.users (tenant_id, email)` as the concurrency arbiter — no such index exists** (independent critic F1, BLOCKER; repo-verified against `000002:6`/`:53` and `store.go:128-130`) | Corrected in §5: the arbiter is `identifiers_unique (tenant_id, type, normalized_value)` at `directory/migrations/000004_credentials.up.sql:50`, which fires at step 5 (`EnsureTx`), not step 3. Added the constraint+type → error mapping table, the `pgconn.PgError` detection rule (bare `23505` would swallow unrelated violations), the step-5 branch in §6.3's diagram, and restated **I8** so it cannot pass vacuously. No DDL and no reversal of M1.5 decision A. |
| **C8** | **New `recordMutation` call sites had no pinned event subject** (independent critic F9) | Step 7 now names `action` + `outbox.Subject*` per call site (`SubjectUserCreated` / `SubjectUserUpdated` ×3), and records that the catalog has **no** `iam.v1.credential.*` subject — adding one is not this slice's call. |
| **C9** | **§3 omitted the session-creation seam entirely** — §6.3/U10/I3 mandate a session ROW at A6, but no `flows` seam can create one (user **Q6 = A**, 2026-11-12) | `flows.Deps` gains `SessionCreate SessionCreator` (`Create(ctx, tx, in session.NewSession) (session.Session, error)`), satisfied by `*session.Store` via a new self-opening `Start(ctx, in)` that mirrors `EndSession` (`session/store.go:425`). Added to §3's `Modified` list (`flows/interfaces.go`, `session/store.go`, `authn.go`). No `pgxpool` in `flows.Deps`; `SessionResolver` untouched. |
| **C10** | **A6 runs two transactions and the failure order was unspecified** (user **Q7 = A**, 2026-11-12) | Order fixed as §6.3 already implied: `CreateSelf` commits first, then `Start`, then cookie + 303; a session fault after the user committed ⇒ terminal **500** (account active, no session, recoverable at `/login`). Recorded in §6.3's diagram and §7's posture table. |
| **C11** | **OIDC registration would leave an orphaned live session** — A6's session #1 vs `finalize`'s #2 (user **Q8 = A**, 2026-11-12) | `nextAfterProfile` ends #1 (`EndSession`) before redirecting to `/consent` when `authRequestID` is present; `consentGET` never reads the cookie (`consent.go:37-59`), so nothing breaks and exactly one session survives. Standalone mode is unchanged. |

| **C12** | **§6.2/§6.4a mandate an A8 ceremony but §3 lists no client-side file** (user **Q9 = A**, 2026-11-13) | `libs/ui/static/ui.js` gains one `data-a-passkey-create` hook driving the already-mounted `/webauthn/registration/{begin,finish}` pair; the button carries `data-a-next` so the hook has its destination. Added to §3's `Modified` list. No inline script (keeps `ui.js:1-5`), no new asset/`assets.go`/shell change, no `020b` amendment, no new seam (`PasskeyDeps.Enabled` already gates the page). |

| **C13** | **U8’s "both values preserved" collided with U13’s secret exclusion** (user **Q10 = A**, 2026-11-13) | A6 preserves `email`/`name`/`method` and re-renders `password`/`confirm` empty on every 422. **U8 amended** (see §8 Q10); U13’s rule now governs both A6 and A7. |

| **C14** | **`kind: array` was specified as "`a-select` multiple", which the repo cannot render** (user **Q11 = A**, 2026-11-13) | Rendered as an `a-checkbox` set (§8 Q11); **U1 amended**. No `020b` amendment, so §2 E8 and index §13 stay true. |
| **C15** | **`contract.FieldErrors` is a new exported type** — the drafted seam returned bare `error`s with no field addressing | `contract/schema.go:44-51`: `[]FieldError` with a deterministic `Error()`. Carries `UpdateProfile` rejections and password-policy failures across the module boundary as `Pointer`-addressed verdicts (`/email`, `/password`, `/name`, `/attr.<path>`), so `flows` can build a `FormSummary` without parsing text. |
| **C16** | **`FieldDescriptor.ReadOnly` needed its meaning pinned** (self-grill: "static text" alone does not say *when*) | `contract/schema.go:23`: `ReadOnly` ⇔ `WritableBy != "self"` (admin- or none-owned). Rendered as static text — **never** a `disabled` input, per `021b` §A7 and U3. |
| **C17** | **The admin create path previously wrote no identifier row** — `ErrEmailTaken` and identifier lookup would never fire for an admin-created user | `users.createTx` now calls `ids.EnsureTx(..., "email", email, emailVerified)` (and `username` when set) in the same tx as the user row (`service.go:162-167`), so A6’s duplicate detection (`C7`’s `identifiers_unique` arbiter) covers admin-created accounts too. |
| **C18** | **`httpapi` duplicated the create/merge sequence** that `flows` A6/A7 need verbatim — and §3’s “`support.go` no change” row was wrong | `internal/httpapi` now delegates through `Deps.Spine *users.Service` (`handler.go:46-49`) — `users.go` calls `Spine.CreateAdminTx`, `attrs.go` calls `Spine.Merge`; `admin.go:72` builds the spine once. One sequence, two callers (D-E3), no cross-module reads. **§3’s “`support.go` no change” is corrected:** `normalizeEmail`/`validEmail`/`mapPasswordErr` were *deleted* from `support.go` (with `net/mail` and `passwordpolicy`) because `internal/users` now owns them — `httpapi` reaches the same vocabulary through the spine instead of keeping a second copy. |
| **C19** | **Three store reads the drafted §4 did not name** | `identifiers.ListTx` (`store.go:179`), `identifiers.EnabledTypesTx` (`store.go:229`), `credentials.HasPasswordTx` (`credentials/store.go:95`). `ListTx` feeds `AccountProfile.Identifiers` (C3/B4), `EnabledTypesTx` tells A6 whether an identifier type is even registered for the tenant, `HasPasswordTx` tells the account centre whether a password exists. |
| **C20** | **Password-policy rejections were a bare 400** | `users.mapPasswordErr` (`service.go:442-451`) converts `passwordpolicy.ErrTooShort|ErrTooLong|ErrOnDenyList` into `FieldErrors{{Pointer: "/password", …}}`; anything else propagates as an unexpected error (500), so a policy miss is a field verdict and a fault stays a fault. |
| **C21** | **`nextRegistrationStep`/`nextAfterProfile` must be able to *fail*** — Q7/Q8 made `EndSession` failure a terminal 500, but a `(string, error)` signature still invites a redirect | Both are `*handler` methods returning `(string, bool)`: `false` ⇒ the caller renders the terminal 500 and **never** issues a `Location`. Keeps the "no redirect after a fault" rule inside the type instead of by convention. |
| **C22** | **A6’s GET default `method` was unspecified** — and with no JS gate the choice decides whether a path is usable in one shot | Default **`password`**. `RegisterPage.PasswordField` is *"rendered only when password chosen (server-rendered, no JS gate)"*, so a passkey default would hide the password rows on first render and force a 422 round-trip just to reveal them. With `password` checked: the password path is complete on render, and the passkey path stays one-shot because its (stale-visible) password rows are ignored when `method=passkey`. Ordering still follows `021b` §A6 — passkey renders first and is labelled recommended. |
| **C23** | **`method=password` with an empty password must not fall through to the credential-less path** | 422 with `FieldErrors{/password}` — the same guard as `confirm`. A user who chose a password always gets one; the `CreateSelf` write is never reached with `Password: ""`. `method=passkey` still writes no credential (Q2 = A). |
| **C24** | **A7 with no session redirects back to `/register`, which would drop the OIDC context** | `302 /register` **preserving `r.URL.RawQuery`** — `authRequestID` (and any other query the authorize request carried) must survive, because `nextAfterProfile` (Q8) reads it on the way to `/consent`. A bare `/register` would silently downgrade an OIDC registration to a standalone one. |
| **C25** | **A8’s post-creation confirmation state had no stated way to be reached** | Reached via `?created=1` on `GET /register/passkey`. It is **client-asserted**: no seam exists to ask "did this subject just complete a ceremony?" and adding one would be speculative (rule 6) for a *display* state that grants no privilege — `Skip` and `Continue` behave identically either way. Recorded here rather than invented as a seam. |
| **C26** | **`RegisterProfilePage.Help` and `RegisterPasskeyPage.Help` would duplicate copy that is already rendered** | Both fields **dropped** from `libs/ui/pages.go`. `shell-auth.html`’s footer already prints *"Need help? Contact your administrator."* on every auth page (`LoginPage`/`ConsentPage` follow the same convention — neither carries a `Help` field), and A8’s benefits primer already answers *"what is a passkey?"*. Rendering them would double the sentence; keeping them unused would break rule 10 (no dead members). |
| **C27** | **Registration establishes a session without proving a factor — nothing in the repo or the design says what to record** (user **Q12 = A**, 2026-11-13) | `NewSession{AMR, AAL, ACR, AuthMethod}` is caller-supplied: `["pwd"]` + AAL 1 + `urn:asmita:acr:pwd` for `method=password` (the password is written in the same tx, so it exists), `[]` + AAL 1 + `urn:asmita:acr:pwd` for `method=passkey` (no ceremony has run and C25 forbids trusting `?created=1`); *(vocabulary note `034b` §3.5, M2.7: the published ACR is now `urn:asmita:aal1` — same value, renamed; this row keeps the as-shipped spelling.)*; `AuthMethod` mirrors `AMR[0]` or `""`, which the INSERT stores as the **empty string** — `auth_method` is `NOT NULL DEFAULT 'pwd'` and the bind has no `NULLIF` (`modules/authn/migrations/000002_authn_sessions.up.sql:18`, `session/store.go:230-233`), so `''` is the "no method" value; no reader branches on it (`store.go:317,352` only scan it back). *(An earlier draft of this row said `session/store.go:214` ⇒ SQL `NULL` — corrected.)* The OIDC sign-in proof carries the same pair, so `finalize` derives `urn:asmita:acr:pwd` from AAL 1 unchanged. **`opstorage.primaryAMR`’s empty fallback flips `"pwd"` → `""`** (`authrequest.go:376-381`) — today unreachable, so no existing caller changes behaviour, and an empty `amr` stops being stamped `pwd` on session #2. |
| **C28** | **An OIDC registration could neither be reached nor handed off to consent** (user **Q13 = A**, 2026-11-13) | Two fixes: `LoginPage.Alternate` + the `login.html` line implementing `021a` §A1’s *New here? Create an account* → `/register` **with `r.URL.RawQuery` preserved** (so `authRequestID` survives the hop, symmetric with C24); and `nextAfterProfile` calling `SignIn.SetSignInProof(Subject, Identifier, AMR/AAL from Q12=A, AuthTime, NextStep:"consent")` **before** `EndSession`, with `RowsAffected == 0` ⇒ terminal 404. `SignInProof.Identifier *string` added (`signin.go` UPDATE gains `identifier = COALESCE($8, identifier)`), mirroring `RememberSession *bool`. |
| **C29** | **§6.3 puts `AttrSchema.Fields(tenant)` on A6’s GET, which makes `/register` fail closed for any tenant with no *published* schema** | **Resolved by user Q14 = A (2026-11-13) — supersedes the "implement as written" default.** `contract.ErrNoActiveSchema` is now exported alongside `contract.ErrEmailTaken`, `users.ErrNoActiveSchema` aliases it (so `errors.Is` still matches in `internal/httpapi` with no call-site change), and `flows` maps **only** `errors.Is(err, contract.ErrNoActiveSchema)` to an empty field list. Every other `Fields` failure ⇒ terminal 500, so deny-closed is preserved for real faults and §4.1's *never an empty slice on failure* rule is untouched. Self-registration now works on a freshly-provisioned tenant (A6 renders, A7's `len==0 ⇒ 303` skips), while A6's GET preflight still catches genuine faults **before** `CreateSelf`. The rest of the original finding stands: `Fields` → `activeSchema` → `GetActiveTx` returns `ok=false` when no version is active → `ErrNoActiveSchema` (`users/readmodel.go:179-181`), and `provision.go` seeds no schema (`EnsureTenant` touches no schema row). Failing on A6 rather than A7 remains deliberate — A7 runs *after* `CreateSelf`, so failing there would strand a half-created account. |
| **C30** | **§3’s `flows.Deps` list omits the reader A7’s GET needs, and its `authn.Deps` names collide with an existing field** | `flows.Deps` gains **`Accounts directorycontract.UserReader`** (§6.4 GET pre-fills from `UserReader.Account`; `contract.AccountProfile.UserMetadata` is the source). On `authn.Deps`, `Users` is already taken by the SAML `UserResolver` (`authn.go`), so the three new fields are **`Attrs`** (`AttributeSchema`), **`SelfUsers`** (`UserWriter`) and **`Account`** (`UserReader`) — `flows` still sees them as `Attrs`/`Users`/`Accounts`. |
| **C31** | **`PasskeyDeps.Enabled` was hardcoded `true` with zero readers, which would render A8’s Create button whose `/webauthn/registration/*` fetch 404s** | It now mirrors `deriver.Enabled()` — false in issuer path mode, where `mount.go` mounts no `/webauthn/` handler at all (`webauthn/tenant.go:111`, `mount.go:127-131`). `deriver` moves above `flowsHandler` in `authn.go` (a reorder only: nothing else in that function reads `flowsHandler`). Existing behaviour is unchanged — the field had no reader before this slice. |
| **C32** | **§6 does not restate the CSRF guard for the three new POST routes** | `registerPOST`, `profilePOST` and `passkeyPOST` take the same `sameOrigin(r)` check every other `flows` POST carries (`032c` D6): missing/foreign `Origin` ⇒ terminal 403 before any parsing, limiter or write. Symmetric with `loginPOST`/`consentPOST`/`mfaPOST`. |
| **C33** | **A7’s JSON encoding per `Kind` was never stated** — and getting it wrong writes values the schema then rejects | Pinned by the directory’s own validator, which is the only authority (`attributeschema/validate.go`): **string-ish** (`string/email/phone/date/uri/enum`) → `strconv.Quote(v)` (JSON string); **number** → the trimmed input kept raw only when `json.Valid`, else `Quote` (so `abc` becomes `"abc"` and the validator reports *expected a number* as a **field** verdict, not a 500); **boolean** → always bare `true`/`false` (a rendered checkbox never submits "absent", and `false` is a valid answer to a `required` boolean); **array** → `["…", …]`, or **`null` when nothing is selected**; **absent** (a `ReadOnly` control that was never rendered) → omit the key entirely. The array/absent split is forced by `validate.go:64-77`: a present `null` **deletes** the stored key (the only thing that clears a value) while an absent key **leaves** it untouched — so `null` is both how "uncheck everything" clears and how `required` correctly fires. |
| **C34** | **`RegisterPasskeyPage` as drafted cannot be built as written** | Three changes to §6.2’s struct: **`Next Link` → `Continue Button`** — `nextAfterProfile` performs `EndSession` (Q8/C21) and a GET never mutates (`032c` D25), so the confirmation state’s only exit has to be a POST, like every other flow transition here; **`Summary` dropped** — A8 has no non-terminal error to render (`passkeyGET/POST` failures are terminal 403/404/500) and the ceremony’s own loading/cancelled state is announced through `ui.js`’s existing `announce()` rather than a server-rendered field; **`Create` renders raw** in `register-passkey.html` with `data-a-passkey-create` + `data-a-next`, using the `enrol-totp.html` `a-copy` precedent — `a-button` has no data-attribute slot and adding one would be the `020b` amendment §2 E8 forbids. The hook derives the `/webauthn/` base from `location.pathname` (the route always ends `/register/passkey`), so no extra page field is needed. |
| **C35** | **A6 accepted `method=password` with an empty password and answered success** (user **Q15 = A**, 2026-11-15) | `registerPOST` now treats `method` as authoritative before any write: `passkey` ⇒ `password`/`confirm` forced to `""` (a body-supplied password is ignored, never stored), `password` ⇒ empty ⇒ **422 `/password "must not be empty"`**, then `password != confirm` ⇒ 422 `/password_confirm`, then unknown ⇒ 422 `/method`. Order is fixed: `method` first (it decides whether a password is even in scope), then presence, then equality — so an unknown method never reports a password problem. `createTx`'s `if a.Password != ""` guard (`users/service.go:173-177`) is now unreachable from A6 but stays live for `CreateAdminTx`. One U-test added (`U22`). |
| **C36** | **A6's 422 copy for `/password`, `/password_confirm` and `/method` was never stated, and Q15's draft pointed at a copy that does not exist** | There is no shared required-password string in the repo: `mapPasswordErr` (`users/service.go:445-454`) only forwards `passwordpolicy.ErrTooShort`/`ErrTooLong`/`ErrOnDenyList`, and `httpapi/users.go` has **no** required-password rule at all (its only field copy is `"/name" "must not be empty"` at `users.go:137`). The directory's own `"/name"`/`"/email"` verdicts already come back from `CreateSelf`, so only three strings are A6's to own: **`/password` → `"must not be empty"`** (same shape as the directory's `/name` copy), **`/password_confirm` → `"passwords do not match"`**, **`/method` → `"choose how you would like to sign in"`** (never "invalid" — the choice is what failed, not the value's format). The `FormSummary.Heading` for every A6 422 is **`"We couldn't create your account"`**: `a-form-summary` renders its `<h2>` unconditionally, so an empty heading would be an axe "empty heading" violation — the same reason `renderA2` carries `"We couldn't sign you in"`. Q15's `httpapi/users.go` pointer is corrected in §8/§7. |
| **C37** | **§6.4a's verbatim `nextRegistrationStep` snippet predates C21/Q8/Q13 and cannot be built as written** — it takes a `deps Deps` value the handler does not have, returns a bare route string with nowhere to carry "the response was already written", and cannot express Q13's `ErrAuthRequestNotFound ⇒ terminal 404` alongside C21's terminal 500 | §6.4a rewritten: both helpers are `*handler` methods that **write the response themselves** and return `bool` (true ⇒ a 303 went out; false ⇒ the terminal error page was already written with the right status — 404 for the consumed-row guard, 500 otherwise). C21's rule ("no redirect after a fault") is preserved and made structural rather than by convention; the caller never touches a `Location` on the `false` branch. |
| **C38** | **A blank rendered input encodes as `""`, which silently defeats `required`** — `validate.go` treats a present non-`null` value as *present*, and `validateStringish` with `MinLength == 0` accepts `""`, so a required string left empty would pass requiredness and be stored as an empty string; `""` also makes a *clear* impossible, because `null` is the directory's only delete | **A blank rendered value encodes as `null`, never `""`** — for every string-ish kind (`string/email/phone/date/uri/enum`) and for `number`. `null` is both facts the design needs: required correctly fires on the merged bag, and clearing a previously-stored value actually removes it. Extends **C33**, which pinned the *non-empty* encodings; C33's `absent ⇒ omit` and `boolean ⇒ always true/false` rules are unchanged. One test added (**U24**). |
| **C39** | **§6.2/021b's "required → optional → sensitive" leaves a field that is *both* required and sensitive between two buckets** | Bucket decided as **required wins**: `021b` §A7 states the absolute *"Required fields are never below the fold of an optional one"*, which outranks the sensitivity ordering, so the buckets are `required` (0) → `optional` (1) → `optional ∩ sensitive` (2), sorted with `sort.SliceStable` so declaration order survives inside each bucket (**U5** unchanged). A required sensitive attribute therefore renders with the other required fields and keeps its visibility hint. |
| **C40** | **Four of the nine `Kind`s cannot be wrapped in `a-field`** — it always emits `<label for="…">`: a boolean/array row would then show the attribute name **twice** (`a-checkbox` carries its own label), an enum ≤4 row would duplicate `a-radio-group`'s `<legend>` and point `for` at nothing (radios are `id="<name>-<value>"`), and a `ReadOnly` row has no control at all, so `for` would orphan — and `021b` §A7 forbids rendering it as an input | `descriptorField` returns a `Field` with an **empty `Label`** for those four rows and a `Body` that carries the whole row (fieldset+legend, checkbox set, or the static `<p class="a-attr__value">` block, with the hint/error lines appended raw where the control has no slot). `register-profile.html` renders `{{if .Label}}{{template "a-field" .}}{{else}}{{.Body}}{{end}}` — a **page** template this slice owns, so no `020b` component changes (`a-field` itself is untouched) and no orphan or duplicate label survives. Rows with a `Label` (string/email/phone/number/date/uri, enum>4) keep the ordinary `a-field` path. One test added (**U23**). |
| **C41** | **`kind: array` was specified as an `a-checkbox` set over an option list that can never exist** (user **Q16 = A**, 2026-11-15 — supersedes Q11's wording for `array`) | Rendered as an `a-textarea`, one value per line, split/trimmed/empties dropped into a JSON array (all-blank ⇒ `null`, per C38). `compile.go:280-282` rejects `rules.enum` for `array`, so `Enum` is always `nil` and a checkbox set would render zero controls; `010` §3.2 confirms `array` is free-form and `validate.go:146-166` keeps `max_items`/`unique_items`/element `max_length` in the directory. No `020b` amendment, no new JS, no directory change. **U1 amended**, **U24** + **I18** added. |
| **C42** | **§5's own step order left a single-request enumeration oracle on A6** — the password-policy verdict (step 6) ran *after* both account-existence signals (step 3 `FindActiveUserByEmail`, step 5 `identifiers_unique` 23505), and §7 states A6 never checks policy itself, so a deliberately short password answered **303 when the address was taken** and **422 `/password` when it was free** | **User Q17 = A (2026-11-15): the policy verdict is hoisted to §5 step 1a**, ahead of every existence signal, via a new read-only `credentials.Store.CheckPasswordPolicyTx(ctx, tx, tenantID, plaintext)` (read + `Parse` + `Validate`, no write) that `SetPasswordTx` now shares through one private read+parse+validate helper — so the policy document is parsed in one place and still enforced on `users.SetPassword` and `credentials.Store.SetPassword`. Directory-only: **no new cross-module seam**, §6.3's decoy and **U11** unchanged, `SetPasswordTx`'s `userID` dependency untouched. §5 gains step 1a (existing step numbers 2–7 keep their meaning, so every `§5 step N` reference stays valid), §7's *A6 password minimum* row amended, **I19** added. Side effect recorded: the **admin** path's precedence changes — a weak password plus a taken address now answers 422 `/password` instead of 409 `ErrEmailTaken`. |
| **C43** | **A7's `FormSummary.Heading` was never stated, and an empty one is an axe violation** (user **Q18 = A**, 2026-11-15) | `profilePOST`'s 422 renders `Heading: "We couldn't save your details"` — the third member of the family C36 started (A1/A2 *"We couldn't sign you in"*, A6 *"We couldn't create your account"*). `forms.html`'s `{{define "a-form-summary"}}` has no `{{if}}` around `<h2>`, so the heading is mandatory on every summary this slice renders; `021b` §A7 owns the slot and leaves the string to the implementation. One constant in `flows/register.go`, no `021b` amendment. |
| **C44** | **A8's confirmation-state exit button had no label** (user **Q19 = A**, 2026-11-15) | `RegisterPasskeyPage.Continue` renders `Label: "Continue"`, matching A7's own submit so the wizard reads *Create account → Continue → Continue*. C34 introduced the field by converting the drafted `Next Link` to a `Button` and §6.2/`021b` §A8 never named the label; `register-passkey.html:8` needs one or `a-button` emits an axe empty-button violation. `"Finish"` and `"Go to my account"` were rejected as outcome-claims that are false on the OIDC branch (`nextAfterProfile` → `/consent`). |
| **C45** | **A6's `method` radio offered `passkey` unconditionally, which on a path-issuer deployment leads to a locked account** (user **Q20 = A**, 2026-11-15) | `renderRegister` builds `MethodGroup.Options` from `h.deps.Passkeys.Enabled`: the `passkey` option is emitted **only when enabled** (first, per `021b` §A6 *shown first when available*), and `a6Values.method` defaults to `password` so `MethodGroup.Value` always names a rendered option. This closes the only path where Q15's forced `password=""` (no credential row) plus `nextRegistrationStep`'s `Enabled==false` (skip A8) could produce a subject with no credential at all. `032ea` §6.2's struct comment amended in the same change; **U19** asserts both branches. A hand-crafted `method=passkey` body still takes Q15's `""` route unchanged — the gate changes what is *offered*, never what is *accepted*. |

### 11.1 Build-time decisions (implementation-level; no design change)

| # | Item | Disposition |
| --- | --- | --- |
| **C46** | **U1's `array` row is self-wrapping** (C41 put the whole `a-textarea` row into `Body`), so it carries no `a-field` label | U1's `array` expectation is `wantLabel: false`; the label text rides the `a-textarea`'s own `Label`. Recorded because the table's other eight kinds assert `wantLabel: true`. |
| **C47** | **I6's planned step-6 `SetPasswordTx` fault injection is unreachable** after C42/Q17 hoisted the policy verdict into step 1a (a weak password now 422s before step 6 is ever reached) | I6's deepest *injectable* failure is the **step-5** `identifiers_unique` arbiter (a second create with the same email ⇒ `contract.ErrEmailTaken`, uniform 303, no partial row). Assertion unchanged in kind — "a mid-spine failure rolls the whole tx back" — only the injection point moved. |
| **C48** | **I12's zero-attribute schema is unpublishable** — `attributeschema.compile` rejects `attributes: []` | The zero-attribute case folds into **I17** (no *published* schema at all, i.e. `ErrNoActiveSchema`), which is the reachable shape of the same condition. I12's remaining assertion (a schema whose every attribute is `readable_by != self`) stands. |
| **C49** | **I16's "passkey option enabled" half is unit-only** | The integration env runs `IssuerMode: "path"`, where `Deriver.Enabled()` is false by construction (C31), so the enabled branch can only be asserted at the unit level (U19's second subtest). I16 keeps the disabled half (the option is absent, `method=passkey` is still accepted with no credential). |
| **C50** | **`users.Service.selfReadableBag` must treat `ErrNoActiveSchema` as `{}`** — erroring instead made A7's GET 500 for every tenant with no published schema | Deny-closed is preserved in the direction that matters: *nothing declared ⇒ nothing readable*, so the account page renders the identity block and no attribute rows. Any other `activeSchema` error still propagates (500). Same rule as C29, applied to the read model. |
| **C51** | **`mergeMap` returned the unmarshalled `merged` bag before its `fieldErrs`** — a caller checking `err == nil` would have written a bag the schema had just rejected | `mergeMap` returns `(merged, fieldErrs, err)` with `fieldErrs` populated **first**; `UpdateProfile` returns `nil, fieldErrs, nil` on a validation verdict so no write path can observe a partially-valid merged map. |
| **C52** | **Q16's "all-blank `array` ⇒ `null`" resolves to the key being ABSENT**, not to a JSON `null` | `010` §3.4 rule 6 makes a present `null` a **delete**, which is exactly what an all-blank textarea means ("I cleared it"). The encoder therefore emits `null` only when at least one non-blank line exists (C38/C41); an all-blank submission omits the key. One assertion in **U24** covers it. |
| **C53** | **The shared create spine now always writes the `email` identifier**, where the admin path previously wrote only `username` | Deliberate (C17): the two paths must agree on what an account is addressable by, or A6's `identifiers_unique` arbiter would never fire for admin-created users. `TestCreateUserWithCredentials`'s expectation moves **1 → 2** identifiers, with the reason in the test. |
| **C54** | **`AccountProfile.Identifiers[].Enabled` is `false` for `email`** under the default tenant `login_policy` (`enabled_identifier_types: ["username"]`) | Correct, not a bug: `Enabled` answers *"may this identifier be used to sign in"*, and the default policy only admits `username`. `032ec`'s B4 renders the row with its "not used for sign-in" state; no directory change. |
| **C55** | **The admin create path now answers one `unprocessable("validation failed", …)` summary** instead of the two metadata-specific summaries (`"invalid user_metadata"` / `"invalid app_metadata"`) | Consequence of C18: the spine returns `contract.FieldErrors` with `Pointer`s, so `httpapi` maps them uniformly (`mapCreateErr`) rather than re-deciding which bag failed. No test asserted the old strings, and the design's §5 mapping table pins the per-field verdicts (e.g. `/username` for a taken username), not the summary sentence. |
| **C56** | **`ui.Render` never sets a status**, so a 422 form re-render would have gone out as `200` | `flows` gains `pageStatus` (buffers into `bytes.Buffer`, sets `Content-Type`, writes the explicit status) + `renderPage(io.Writer, …)`; `page` stays the 200 path. A re-render on validation failure is therefore a real `422` **and** a fully buffered body (a render fault still cannot emit a partial page — it becomes a terminal 500 before anything is written). |
| **C57** | **A6's `/method` error anchor had no target** — `a-radio-group` puts `id="<groupID>-<value>"` on the radios but no id on the fieldset, so `#method` resolved to nothing | `register.html` wraps the group in `<div id="method">`. Page-level template this slice owns ⇒ no `020b` component change. |
| **C58** | **A6's password-mismatch anchor is the control id `confirm`**, not `/password_confirm` (C36's drafted pointer) | C36's *copy* stands; the *anchor* must land on a rendered control, and the confirm input's id is `confirm` (U8 amended in the same change). The `FieldErrors` pointer remains `/password_confirm` — pointer is the contract, anchor is the DOM id, and `uiFieldErrors` maps the former to the latter. |
| **C59** | **U11 amended for observability, not for behaviour** | The success branch's argon2 runs **inside `CreateSelf`**, so it is invisible from `flows`; U11 therefore asserts *zero* decoy calls on success and **exactly one** on the duplicate branch. The OWASP property (the duplicate branch is not measurably faster) is unchanged — it is what the decoy is for — but the test now asserts what the package can actually observe. |
| **C60** | **`authn.Deps` field names confirmed as C30's** | `Attrs` / `SelfUsers` / `Account` (not `Users`, which the SAML `UserResolver` owns). `cmd/asmita/authn.go` builds **one** `directory.UserDeps` literal and hands it to both `NewUserWriter` and `NewUserReader` (in-session critic F2). |
| **C61** | **One unit test beyond the plan: `TestPasskeyStepUnreachableWhenDisabled`** (in-session critic F3) | A8 is not part of the flow when the tenant cannot serve a ceremony, so a direct `GET`/`POST /register/passkey` takes the terminal exit instead of rendering an offer whose create hook has no route behind it (same posture as `nextRegistrationStep`). Two subtests (GET and POST). |

## 12. Independent critic record

### Round 1 — self-grill (`design-grill` answers 1–17 + §2b probes), 2026-11-11

**Verdict: APPROVED WITH CHANGES — all findings applied or posed; no open BLOCKER.** One MAJOR
was structural and is posed as **§8 Q5** rather than guessed at.

| Probe | Result | Finding |
| --- | --- | --- |
| **P1** tenancy/RLS execution trace | **PASS** | §5's contract adapter opens `tenancy.Begin` and defers `Rollback`; every store method takes an open `pgx.Tx`. No query on the bare pool. |
| **P2** branch equivalence (enumeration oracle) | **RESOLVED — §8 Q5 answered A (2026-11-11)** | §6.3's diagram answers `ErrEmailTaken` with `200 + hedge copy` and success with `303 + Set-Cookie + /register/profile`, while the prose directly below demands *"same copy, same status, same timing as success."* The divergence is structural, not a drafting slip: Q5 activates immediately with no email step, so a duplicate has no session to send onward with. D-E6 (uniform) and D-E7/Q8 (auto sign-in) are both your decisions and they conflict here. Posing it rather than picking. |
| **P3** error taxonomy | **PASS** | `ErrEmailTaken` → uniform 200 (D-E6, never a 409); `FieldError` → 422 + `FormSummary`, values preserved; any other → 500 deny-closed; `Fields` failure → terminal 500 (never an empty form); `Validate` infrastructure failure → reject (never accept). |
| **P4** call-site & test-feasibility | **1 MINOR → C6** | `contract.AttributeSchema.Validate` is exported with no caller in this slice (`UpdateProfile` calls the *internal* validator). Recorded as **C6** with a named milestone consumer (M4.4 SCIM dry-run, M5.1 admin preview) rather than left as an unexplained seam member. `IdentifierRow` is consumed by `032ec` §9.1; `UserReader` by A7/B1/B2. |
| **P5** read/write validation symmetry | **1 MINOR → fixed in §7** | Reads and writes were not explicitly contrasted. Added: **writes strict, reads permissive** — a stored row older than today's schema is shown, not swallowed; hiding a value the user owns would be silent data loss, accepting it on write would be a hole. |
| **P6** reconciliation sweep | **PASS** | C1–C5 all recorded; `032e` index's *"three sub-designs"* → four and the `032ec`/`032ed` §3 ownership rows corrected in the same pass; no stale cross-references left. |

**Answers 1–17:** §0 why-preamble present (problem → value → criticality with the M2.5 row) ·
options set with a recommendation for every decision (E1–E8) · implementation-ready (verbatim
seams, exact file list, enumerated test plan) · §8 open questions · §10 verify record · §11
corrections · §13 same-change docs · no new Go dependency · no speculative code beyond C6's named
consumer · module boundary held (`directory/contract` is the only cross-module surface).

### Round 2 — independent critic (`design-critic` agent), 2026-11-11

**Verdict: REWORK → all four findings for this doc applied; re-grill required on F1/F2 only.**

| # | Sev | Finding | Disposition |
| --- | --- | --- | --- |
| **F1** | **BLOCKER** | §5 named *"the existing partial unique index on `directory.users (tenant_id, email)`"* as the race arbiter. **No such index exists** — `000002:6` and `:53` state uniqueness is *code-enforced* with *no DB index* (M1.5 decision A), and `FindActiveUserByEmail` (`store.go:128-130`) is a non-locking SELECT. The real arbiter is `identifiers_unique` (`directory/migrations/000004_credentials.up.sql:50`), which fires at **step 5**, so the race loser's mapping was unspecified and would have been a **500** — failing D-E6 and making **I8** unprovable. | **Applied.** §5 rewritten: constraint named with its file:line, the `23505` + `ConstraintName` detection rule (a bare `23505` check would swallow unrelated violations), a constraint→error mapping table, the step-5 branch added to §6.3's diagram, **I8** restated so it cannot pass vacuously, correction **C7**. No DDL; M1.5 decision A stands. |
| **F4** | **MAJOR** | §8 **Q4** (*"No session is created"*) and **Q5-A** (*"both branches set the session cookie"*) recommend opposite rules for the same branch, and **U10** encoded Q4's side — a reviewer could approve both and hand the implementer a contradiction. | **Applied.** Q4 re-scoped to *"no session **row**"* and marked **superseded in wording by Q5** (Q5 first; Q4 then follows); **U10** marked explicitly contingent on Q5 with both assertion variants spelled out. |
| **F7** | **MINOR** | `authn.login.require_verified_identifier` ships with no consumer anywhere in the set (`032ec` only records why it was not built there), so the handoff named no owner. | **Applied.** Added to the index's *Out of scope* table as its own row: registered here (retiring the `032a` §8 Q1 carry-forward), **enforcement** belongs to a follow-up login-gate slice with no milestone row yet; default `false`, so nothing behaves differently. |
| **F9** | **MINOR** | No `outbox.Subject*` constant was pinned for any new `recordMutation` call site — zero `iam.v1.` hits across the four docs. | **Applied.** §5 step 7 now pins `action` + subject per call site (`SubjectUserCreated`, `SubjectUserUpdated` ×3) and records that the catalog has **no** `iam.v1.credential.*` subject, so adding one is explicitly not this slice's call. Correction **C8**. |
| **F11** | **NIT** | Four citations drifted: `users.go:28-37` → `:25-34`, `users.go:83` → `:81`, `support.go:137-146` → `:131`, `interfaces.go:137-143` → `:137-153`. | **All four corrected** (each re-checked against HEAD). |

**Probes after correction:** P1 PASS · P2 PASS (post-Q5) · P3 PASS · P4 PASS (C6/C8) ·
P5 PASS · P6 PASS (F7/F8/F11 cleared).

### Round 3 — implementation critic (after the build, 2026-11-17)

Run **in-session** (the `implementation-critic` subagent was unavailable — provider usage limit);
same generator ≠ evaluator separation, diff read cold against `HEAD`.

**Verdict: APPROVED WITH CHANGES — three findings, all in-scope, all applied.**

| # | Sev | Finding | Disposition |
| --- | --- | --- | --- |
| **F1** | MINOR | `flows/register.go`'s `uniformTakenResponse` comment claimed *"U11 asserts one hash on each"* — false after C59 (the success branch's hash is inside `CreateSelf`, invisible to this package), so the comment documented a test that does not exist | Comment rewritten to describe the amended U11 (zero observable decoy calls on success, exactly one on the duplicate branch). |
| **F2** | MINOR | `cmd/asmita/authn.go` built `directory.UserDeps{…}` **twice**, once per seam — two literals that could drift (a second `SystemPool`/`Audit`/`Log` wiring) | Hoisted to one `userDeps := directory.UserDeps{…}` used by `NewUserWriter` and `NewUserReader` (C60). |
| **F3** | MAJOR | `passkeyGET`/`passkeyPOST` rendered and accepted A8 even when `Passkeys.Enabled == false` — reachable by typing the URL, and on a path-issuer deployment the create hook's `/webauthn/registration/*` route is not mounted at all, so the page offered a button that could only 404 | Both handlers now take the terminal exit (`nextAfterProfile`) when the ceremony is unservable, matching `nextRegistrationStep`'s own gate; new unit test `TestPasskeyStepUnreachableWhenDisabled` (GET + POST) proves it (C61). |

No finding changed the approved design; C46–C61 are implementation-level records.

## 13. Same-change docs

- `modules/directory/README.md` — `contract.AttributeSchema`, `contract.UserWriter`, `internal/users`.
- `modules/authn/README.md` — `/register`, `/register/profile`, `/register/passkey`,
  `RegisterLimiter`, `nextRegistrationStep`, the new key.
- `docs/STRUCTURE.md` §5 — no new env; note the new `directory/contract` surface in the dependency
  inventory if §5 lists contract seams.
- `021b` §A6 — deviation note for **D-E5** (identifiers land at `verified=false`, so activation is
  immediate) and for **D-E6 as answered by §8 Q5 A**: §A6's stated no-hedge rationale assumes
  verify-before-activate, and the hedge copy the D-E6 rule originally carried is **not rendered at
  all** — both branches leave A6 with the identical 303 + cookie, so there is nothing to hedge.
  `021b` §A6's duplicate branch and the *"Check your email…"* copy are therefore both superseded.
- `021b` §A8 — **built here** (§8 Q2 follow-up A): record that A8 moved from M2.3's header to
  `032e`'s scope, and that its `Skip for now` stays unconditional because the zero-credential
  window is accepted with A11 as its mitigation.
- `021b` §A6 — **deviation (§8 Q3 A):** a required `Name` row is added to the drawing's email +
  method + password set, because `name` is a reserved column-backed field that A7 can never
  collect and §A7 may be skipped entirely.
- `021b` §A7 — **deviation (§8 Q3 A):** the drawn `* Full name ← required first` is **not**
  rendered; the name is collected once, at A6. A7 stays purely schema-driven so its
  *"skip entirely when empty"* state remains true.
- `032a` §8 Q1 — "lands with `032e`" → landed here (key registered).
- HTML companion: `032ea-seams-registration.html`.
