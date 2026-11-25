# 032ec — The account centre, identity surfaces: B1–B5

> **Status**: `APPROVED` — **user, 2026-11-12**. Both grill rounds are recorded (self-grill +
> independent `design-critic`), and every open question in this set is answered.
> **Parent**: [`032e-registration-selfservice.md`](032e-registration-selfservice.md) (shared
> decisions **D-E1…D-E11** bind here) · **Slice**: S4 · **Part**: 3 (`M2`)
> **Research**: [`2026-11-10-technical-registration-selfservice.md`](../../research/2026-11-10-technical-registration-selfservice.md)
> axis 3 (F3.1–F3.5, R3.1–R3.3).
> **Wireframes**: [`022a-overview-profile.md`](../UX-design/022a-overview-profile.md) §B1–§B4 ·
> [`022b-factors-sessions.md`](../UX-design/022b-factors-sessions.md) §B5.
> **Depends**: **`032ea`** (`AttributeSchema`, `UserWriter`, `UserReader`) · `033` (account shell,
> `SessionResolver`, `DefaultStepUpChecker`, `/reauth`) · `026` (WebAuthn ceremonies + store) ·
> `032d` (`MFA.TOTPStatus`/`HasBackupCodes` for B1's posture strip).
> **Sibling**: [`032ed-sessions-danger.md`](032ed-sessions-danger.md) — B8–B10 + A13–A16.
> **Ships migration `000013_authn_passkey_label`** (after `032eb`'s `000012`).

## 0. Why we're building this

### Problem statement

`033` opened `/account` and shipped exactly three pages behind it — Overview, Authenticator app,
Backup codes (`033` D11) — and left `accountNavItems()` carrying the comment *"032e appends"*
(`modules/authn/internal/flows/account.go:59-65`). The four surfaces a user needs most are missing:
there is **no way to see or edit your own profile**, **no way to change your own password**,
**no way to see or change your sign-in identifiers**, and **no way to see or remove your own
passkeys**. `accountHome` deliberately renders *"no identity text"* and notes that `sess` is carried
*"for the 032e B8 identity line, unused here by design"* (`account.go:67-71`) — the hub is a shell
with no hub content. Behind those pages, three seams are absent: `directory/contract` has **no
reader** for `user_metadata` (only `UserResolver`, which returns a subject id —
`contract/resolver.go:23-31`), **no self-service identifier write**, and `authn/contract.PasskeyCredential`
carries **no label**, so a passkey cannot be renamed as `022b` §B5 draws.

### Value

This is the half of M2.5 that makes `/account` a product rather than a placeholder: the identity
line the hub promises, the schema-driven profile editor that consumes `032ea`'s `AttributeSchema`
(the second half of *"flows collect profile attributes per schema"*), a password change behind
step-up that contains the blast radius, identifier change under verify-before-change, and passkey
management that completes the M2.3 story (enrol → login → **manage**). It closes `spec.md` §5.1's
`B-profile`/`B-password`/`B-identifiers`/`B-passkeys` rows and retires the `033` §1.2 handover of
**B1–B5**.

### Criticality & priority

Blast radius if wrong: a B2 that could reach `app_metadata` lets a user edit their own
authorization data (defeats the M1.3 trust split); a B3 that changes the password **without**
containing sessions leaves a hijacker's session alive after the victim resets — the exact attack
recovery exists to stop; a B4 that removes the old identifier before the new one is proven locks
the user out permanently; and a B5 remove that deletes the last factor is a self-inflicted
lock-out. **Priority: `032ec` is the first-wave successor of `032ea`** and must land before
`032ed` (whose nav append depends on this doc's list).

**Task id + Depends → Done when** (restated from `MILESTONES.md`):
> **`M2.5`** · *Depends* `UX.6`, `1.3`, `2.2` → *Done when* **"flows collect profile attributes per
> schema; validation rejections are server-side and safe."**

B2 is the second half of that sentence (B7/A7 in `032ea` is the first); B3/B4/B5 retire the
`033` §1.2 handover and `022b` §B5's `M2.3`-owned page.

---

## 1. Scope

**In**: B1 identity line + posture strip; B2 profile (schema form); B3 password; B4 identifiers
(verify-before-change); B5 passkeys (list / create / rename / remove); the four `stepUpTitles`
rows these pages need; the nav entries for B2–B5; two `directory/contract` `UserWriter` methods for
B4; `PasskeyCredential.Label` + migration `000013`.

**Out**: B6/B7 (built by `033`); B8/B9/B10, A13's other titles, A14–A16 → **`032ed`**; the D017
per-action step-up policy key (D-E10); M3.4 attribute-visibility policy (the schema's own
`writable_by` already authorises B2 — research F3.2); `D017`'s purge/`restore_until` work; a
"change username" flow beyond the types `enabled_identifier_types` already permits.

**Priority & scope check**: product, required by the part's proof gate and by the `033` handover
⇒ **now**. The `label` column is a one-line `ALTER` required to render a wireframe slot ⇒ **now,
slim**. The `enabled_identifier_types` reader already exists directory-side
(`identifiers/store.go:206`), so no new config work. **No new Go dependencies.**

---

## 2. Decisions

### E17 — how B1's posture strip stays honest when a reader fails

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **One `UserReader.Account` call for the identity block + one reader per posture row; a failing row renders `a-alert` with `retry`, never blanks the hub** | `022a` §B1 states row verbatim: *"error = panel-level `a-alert` with retry; a failed panel never blanks the whole hub."* Each posture fact comes from a different seam (`PasswordSet` from `UserReader`, MFA from `MFA.TOTPStatus`, passkeys from `PasskeyReader.CountCredentials`, backup codes from `MFA.HasBackupCodes`, sessions from `SessionReader.ListSessions`), so a single all-or-nothing aggregate would let one broken seam delete five working facts. |
| B | One aggregate RPC returning the whole strip | Cheapest call count, but invents an aggregation seam across three modules' contracts for one page, and a single failure blanks everything — explicitly forbidden by the wireframe. |
| C | Render the strip client-side from the existing JSON endpoints | Breaks the no-JS posture `032c`/`033` established (server-rendered + PRG), and `GET /webauthn/credentials` is the only JSON endpoint that exists. |

### E18 — B2's save granularity

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **Per-group save, as drawn** — one `<form>` per `a-attribute-list` group, each with its own `Save` + `Cancel`, posting to the same route with a `group` field | `022a` §B2: *"per-group `Form` + save"* and *"`[=== Save ===] [ Cancel ]` ← save per group"*. Doc-literal, keeps each POST small (a partial bag), and means one group's validation failure never discards the user's edits in another. |
| B | One form, one Save for the whole profile | Simpler, but a single rejected field rolls back every other edit the user made — the largest abandonment cause on settings pages, and it contradicts the drawing. |
| C | Per-attribute autosave (HTMX on blur) | Needs the `LiveRegion`/HTMX wiring `019` §5.1 mentions as *optional*; `032b`/`033` shipped no HTMX dependency. Speculative for v1. |

### E19 — where B3's step-up sits

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **On GET: `readStepUp`/`stepUpModal` render the A13 modal first; the form is behind it** (the `033` `account_backupcodes.go:151-152` pattern, copied) | `022a` §B3 wireframe caption: *"(re-auth: A13 modal opens first — \"Confirm it's you before changing your password\")"*; slot list: *"step-up trigger … **fresh-step-up carrier** required (F7)"*. Matches B6/B7 exactly — one machinery, four consumers. |
| B | Check on POST and redirect back with `?stepup=password_change` | Works, but renders the password form to a user who then cannot submit it, and the wireframe puts the modal on entry. Also diverges from how B6/B7 were built. |
| C | No step-up; just the password form | Violates `022` §7 ("sensitive actions require step-up") and `022a` §B3's own slot. Rejected. |

### E20 — how B4's verify-before-change lands (**user Q9, 2026-11-11**)

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **Hold both identifier rows — no pending table, no directory migration** | `directory.identifiers` already permits several `email` rows per user (the only per-user uniqueness is `ux_identifiers_one_username`, `000004:55`). So: `AddIdentifier` inserts the new value as `verified=false` **and leaves the old row in place** (the old identifier keeps working — `022a` §B4's "old stays valid"); the pending region renders from that row; `ApplyIdentifierChange` marks the new `verified=true`, **deletes the old row**, notifies the old address through `032eb`'s `Notifier`, and calls `RevokeAllOthers`. Verification rides `032eb`'s `authn.recovery_codes` with `purpose='identifier_change'`. **Zero DDL.** |
| B | A `directory.identifier_changes` pending table (`000011`) | Strictly stronger — an unconfirmed value exists nowhere, so it is never resolvable by `IdentifierResolver` even with `require_verified_identifier=false`. Cost: one migration, one store, one cleanup story, for a state the two-row approach already expresses. Rejected as unnecessary. |
| C | Change immediately, drop the old row, verify afterwards | Loses the account on a typo — the precise failure `022a` §B4's pending region exists to prevent. Rejected. |

**Consequence (recorded, not hidden):** with the D-E5 default `require_verified_identifier=false`,
the *new* value is also usable for login during the pending window. Setting that key `true` closes
it per-tenant. This is the same posture D-E5 chose for registration, applied consistently.

### E21 — B5 rename: ship the `label` column or defer

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **Ship migration `000013_authn_passkey_label`** — `ADD COLUMN IF NOT EXISTS label text NOT NULL DEFAULT ''`, plus `PasskeyCredential.Label` and a `RenameCredential` store method | `022b` §B5 draws `[ Rename ] [ Remove ]` per row and marks rename *"v1, Q10"*. Without a column the row can only ever show `AAGUIDName` ("iCloud", "YubiKey") — every key from the same vendor is indistinguishable, which is the whole reason rename exists. One idempotent `ALTER`, same house shape as `000011`. |
| B | Defer rename; render `AAGUIDName` + a short id suffix | Keeps the migration count at zero, ships a half-drawn wireframe and a known-usability defect, and the deferral would have to be recorded against `022b` §B5 anyway. |
| C | Store the label in `app_metadata` | Wrong owner (authn credential, not directory profile), and it would make credential metadata visible through the profile read model. Rejected. |

### E22 — B5's lock-out guard: block or warn

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **Warn, never block** — render the guard strip when the subject would be left with no factor at all; allow the removal | `022b` §B5 states *"lock-out guard when the removed key is the last factor"* and the wireframe draws it as a **`!` warning strip**, not a disabled button; the section also says *"No Microsoft-style restricted-recovery state in v1 — warn instead."* Blocking would strand a user who has lost every other factor and cannot pass the guard at all. |
| B | Block removal of the last factor (mirror `033`'s B6 `?error=last_factor`) | Stronger, but `033`'s B6 guard is about a **policy-required** factor (`pol.Required`), whereas B5's guard is about *having any way back in*. Blocking the only escape hatch is a lock-out, not a protection. |
| C | No guard | `022b` mandates it; a user who deletes their last passkey with no password and no TOTP is locked out silently. Rejected. |

### E23 — B5's "Create a passkey"

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **Reuse the shipped `/webauthn/registration/begin|finish` ceremonies behind a step-up gate**; the CTA is disabled with an explanation when `deriver.Enabled()` is false or `authn.webauthn.credential_max` is reached | The ceremonies, store, `Manager` and `Deps.WebAuthn` mount all exist (`026c`; `authn.go:247-266`, `mount.go:100-101`). `026d` already registered `authn.webauthn.credential_max` (`webauthn/policy.go:32`), so the cap guard is a policy read, not new config. Zero new ceremony code. |
| B | A new `/account/passkeys/create` flow | Duplicates `026c`'s begin/finish pair — the exact duplication `032a`/`032c` were built to avoid. |
| C | Link to the `021` A8 enrolment page | No such standalone page exists; A8 is a wireframe section, not a route. |

### E24 — B3's session side-effect (**index O2**)

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **Always `RevokeAllOthers(subject, currentSessionID)`; no session-id rotation** | `022a` §B3 slot: *"success `Notice` stating **sign out all other sessions except current** (N8)"* — it is a stated side-effect, not an option. `contract.SessionWriter.RevokeAllOthers` already exists (`contract/session.go:53`). **Recorded deviation:** ASVS 5.0 V7.2.4 also asks for *rotation of the current* session id on password change; rotation needs a new `SessionWriter.Rotate` seam and a cookie re-issue, and its marginal value over `RevokeAllOthers` is defeating session fixation on a cookie that is already `HttpOnly`/`SameSite`/`Secure` and was minted at login. Accepted gap, recorded in §11. |
| B | A + a new `SessionWriter.Rotate` seam | Fully ASVS-clean; cost is one new contract method, one store path that mints a replacement session, and a cookie re-issue at exactly the moment the user is mid-flow. |
| C | Checkbox: revoke others only when ticked (index O2's original wording) | Contradicts the wireframe, which states the side-effect unconditionally; and a compromise-driven password change is precisely when the box must not be optional. **Rejected — supersedes index O2's recommendation.** |

---

## 3. Package & file layout

### Created

| Path | Contents |
| --- | --- |
| `modules/authn/migrations/000013_authn_passkey_label.up.sql` | §5 verbatim |
| `modules/authn/migrations/000013_authn_passkey_label.down.sql` | §5 verbatim |
| `modules/authn/internal/flows/account_profile.go` | B1 identity + posture strip, B2 (§6, §7) |
| `modules/authn/internal/flows/account_password.go` | B3 (§8) |
| `modules/authn/internal/flows/account_identifiers.go` | B4 (§9) |
| `modules/authn/internal/flows/account_passkeys.go` | B5 (§10) |
| `modules/authn/internal/flows/account_*_test.go` | U1–U20 |
| `modules/authn/internal/flows/account_integration_test.go` | I1–I14 |
| `libs/ui/templates/pages/account-profile.html` | B2 |
| `libs/ui/templates/pages/account-password.html` | B3 |
| `libs/ui/templates/pages/account-identifiers.html` | B4 |
| `libs/ui/templates/pages/account-passkeys.html` | B5 |

### Modified

| Path | Change |
| --- | --- |
| `modules/authn/contract/passkey.go` | `PasskeyCredential` gains `Label string` (§5) |
| `modules/authn/internal/webauthn/store.go` | `ListCredentials` projects `label`; new `RenameCredential(ctx, t, subject, id, label) (bool, error)` (§10.3) |
| `modules/directory/contract/userwriter.go` | **appends** `AddIdentifier` + `ApplyIdentifierChange` (§9.1) — `032ea` owns the file, this doc writes the two additions in full |
| `modules/directory/internal/users/service.go` | implements the two methods on the same shared spine (`032ea` §5) |
| `modules/authn/internal/flows/interfaces.go` | `Deps` gains `Account contract.UserReader`, `Revoker contract.SessionWriter`, `Passkeys Passkeys` (new narrow interface, §10.2) |
| `modules/authn/internal/flows/account.go` | `handleAccount` dispatch gains `/profile`, `/password`, `/identifiers`, `/passkeys`; `accountNavItems()` appends **Profile, Password, Identifiers, Passkeys** (B8–B10 + Danger zone are `032ed`) |
| `modules/authn/internal/flows/stepup.go` | `stepUpTitles` gains four rows (§11) |
| `modules/authn/authn.go` | `Deps` gains `Account contract.UserReader` + `Revoker contract.SessionWriter`; passed into `flows.Deps` (`:222-236`) |
| `cmd/asmita/authn.go` | wires `directory.NewUserReader(...)` beside `Credentials:` (`:48`) |
| `libs/ui/pages.go` | adds `AccountProfilePage`, `AccountPasswordPage`, `AccountIdentifiersPage`, `AccountPasskeysPage` |
| `modules/authn/README.md`, `modules/directory/README.md` | §13 |

**Files deliberately untouched**: `webauthn/flows.go` (the ceremonies are reused, not edited),
`session/*` (revocation goes through the existing `SessionWriter`), `032ea`'s `schema.go`/
`userreader.go`, migrations `000001`–`000012`.

---

## 4. New seams (verbatim)

### 4.1 `flows` — `Passkeys` (a narrow slice of `webauthn.PasskeyStore`)

```go
// Passkeys is the passkey management surface behind B5 (032ec). It is the
// narrow slice of internal/webauthn.PasskeyStore the account pages need —
// the ceremonies themselves stay behind the mounted /webauthn/* handler.
// A nil seam is deny-closed: B5 renders its rows as unavailable and the
// create CTA disabled, never a 500 and never a silent no-op.
type Passkeys interface {
	// ListCredentials returns the subject's credentials for the tenant, with
	// Label populated (000013). An empty slice is a legitimate answer.
	ListCredentials(ctx context.Context, t tenancy.Tenant, subject string) ([]contract.PasskeyCredential, error)
	// RemoveCredential deletes one credential scoped to subject+rpID and
	// returns whether a row existed and how many remain. Idempotent: absent
	// row ⇒ (false, n, nil).
	RemoveCredential(ctx context.Context, t tenancy.Tenant, rpID, subject, id string) (bool, int, error)
	// RenameCredential sets the human label (000013). Idempotent: absent row
	// ⇒ (false, nil). Label is trimmed and capped at 64 runes.
	RenameCredential(ctx context.Context, t tenancy.Tenant, subject, id, label string) (bool, error)
}
```

`webauthn.PasskeyStore` gains `RenameCredential`; the other two methods already exist with these
exact signatures (`webauthn/store.go:298`, and `ListCredentials` at `flows.go:455`'s callee).

### 4.2 `directory/contract` — the two B4 methods (appended to `userwriter.go`)

```go
// AddIdentifier inserts a NEW login identifier for the subject as
// verified=FALSE and LEAVES EVERY EXISTING IDENTIFIER IN PLACE (E20/A): the
// old value keeps working until ApplyIdentifierChange runs, which is what
// 022a §B4's "old stays valid" pending region renders from.
//
// Failures: ErrIdentifierTaken when the tenant already has this value on any
// user. The CALLER of this method must not act on it: 032ea §8 Q5 A makes the
// taken branch take the SAME exit as success (the caller cannot distinguish
// "mine", "someone else's" or "nobody's"), so the error is consumed by the
// handler's decoy/timing path and never reaches the response. Also
// ErrIdentifierType when the type is not in the tenant's
// enabled_identifier_types; a FieldError for a malformed value. Nothing is
// written when any of these fire.
AddIdentifier(ctx context.Context, tenantID, region, subject, typ, value string) error

// ApplyIdentifierChange promotes the pending (verified=false) identifier to
// verified=TRUE and DELETES the previous verified identifier of the same type
// in ONE transaction, then reports the address that was removed so the caller
// can notify it. It is idempotent for an already-applied pair.
//
// It returns ErrNoPending when there is no unverified identifier of that type
// for the subject — a caller-visible state, not a silent no-op, so a double
// submit cannot delete a second identifier.
ApplyIdentifierChange(ctx context.Context, tenantID, region, subject, typ string) (removed string, err error)
```

**The three sentinels, verbatim** (appended to the same `userwriter.go` as `032ea`'s
`ErrEmailTaken` — independent critic F6: a test that asserts a sentinel the doc never declared
forces the implementer to invent the string):

```go
var (
	// ErrIdentifierTaken is returned when the value already exists on ANY user
	// of the tenant. One sentinel for "mine" and "theirs" — the caller must not
	// be able to tell them apart (D-E6).
	ErrIdentifierTaken = errors.New("directory: identifier already in use")

	// ErrIdentifierType is returned when the type is not in the tenant's
	// enabled_identifier_types.
	ErrIdentifierType = errors.New("directory: identifier type not enabled")

	// ErrNoPending is returned by ApplyIdentifierChange when there is no
	// unverified identifier of that type for the subject — a caller-visible
	// state, not a silent no-op.
	ErrNoPending = errors.New("directory: no pending identifier change")
)
```

**Pinned event subjects for the two new `recordMutation` call sites** (independent critic F9 —
the catalog is `directory/internal/outbox/subjects.go`, and no new subject is added):

| Call site | `action` | `subject` | payload |
| --- | --- | --- | --- |
| `AddIdentifier` | `"user.update"` | `outbox.SubjectUserUpdated` (`iam.v1.user.updated`) | `{"field":"identifier","identifier_type":typ}` — **no value** (the identifier is PII, STRUCTURE rule 7) |
| `ApplyIdentifierChange` | `"user.update"` | `outbox.SubjectUserUpdated` | `{"field":"identifier","identifier_type":typ,"removed":<bool>}` — `removed` as a boolean, never the address |

**Why these are writes on `UserWriter` and not a new interface:** they are identity mutations with
the same transactional shape as `UpdateProfile`/`SetPassword` (validate → mutate → outbox → audit,
one tx, `032ea` §5), and a second interface would only re-export the same pool.

---

## 5. Migration `000013_authn_passkey_label` (verbatim)

### `up.sql`

```sql
-- 032ec §5/E21: the human label B5 renames (022b §B5). Idempotent; the
-- DEFAULT '' means every existing credential renders its AAGUID name until
-- the user names it.

ALTER TABLE authn.webauthn_credentials
  ADD COLUMN IF NOT EXISTS label text NOT NULL DEFAULT '';
```

### `down.sql`

```sql
ALTER TABLE authn.webauthn_credentials DROP COLUMN IF EXISTS label;
```

**Replay**: up → down → up green. Dropping the column only discards labels — no credential data.

---

## 6. B1 — the identity line and posture strip

`GET /account` — extends the existing `accountHome` (`account.go:71-90`), which already reserves
`sess` for this.

**Identity block** (one `Account` call, `032ea` §4.3):

| Slot | Source |
| --- | --- |
| `Name` | `AccountProfile.Name` |
| `Username` / `Email` / `Phone` | the matching `AccountProfile` fields |
| `Status` | `AccountProfile.Status` → `● active` / `● disabled` (never user-controlled text) |
| `Region` | `AccountProfile.Region` |

**Posture rows** (one reader each, each degrades alone — E17/A):

| Row | Source | Gap alert when |
| --- | --- | --- |
| `Password` | `AccountProfile.PasswordSet` | `false` → *"not set — set one →"* → B3 |
| `MFA` | `MFA.TOTPStatus` | `!Enabled` → link to B6 (`/account/authenticator`) |
| `Passkeys` | `Passkeys.ListCredentials` → `len` | `0` → link to B5 |
| `Backup codes` | `MFA.HasBackupCodes` | `false` → *"none yet — set up →"* → B7 |
| `Active sessions` | `SessionReader.ListSessions` → count of non-expired | never (a count of 0 is valid) |

Each row that errors renders `a-alert{Variant:"warning", Title:"Couldn't load this row"}` with a
`retry` link to `/account` — **the hub always renders** (`022a` §B1 states row).

**Panels** are `a-card`s linking B2–B10; the Danger-zone link is `032ed`'s nav entry and is
rendered only when that route exists (`033` D11's "no dead links" rule).

---

## 7. B2 — profile

`GET/POST /account/profile`

**GET**
1. `AttrSchema.Fields(tenant)` → error ⇒ panel-level `a-alert` + retry (never an empty form).
2. `UserReader.Account(tenant, subject)` → `UserMetadata` pre-fill — already **filtered to
   `readable_by == self`** by the reader (`032ea` §4.3, §8 Q1), so a hidden attribute's value is
   as hidden as its label.
3. Synthesise the fixed fields per `022a` §B2 N9: `name` editable; `email`/`username`/`phone`
   **read-only** with a `[ Change in Identifiers → ]` link to `/account/identifiers`; and for the
   schema attributes, `Fields` has already applied `032ea` §8 Q1 (answered A) — so whatever it
   returned is renderable, and each one with `WritableBy != "self"` renders as **static text with
   the reason** (*"Managed by your administrator"*), never as a disabled input that invites a
   pointless submit. Anything Q1 marked hidden never arrives here at all (index O4; `019` §5.6:
   an unusable control is not rendered).
4. Render `AccountProfilePage{Fields []Field, Groups, Notice, LiveRegion}` into the account shell.

**POST** (per group — E18/A)

```
ParseForm → group + the submitted attribute values
  → UserWriter.UpdateProfile(tenant, region, subject, input)
       → AttributeSchema.Validate(tenant, subject, "user_metadata", input)   // 032ea §4.1
            ├ fieldErrs ⇒ 422 + FormSummary + PRESERVED values (secrets excluded)
            ├ err       ⇒ 500 (deny-closed — never accept)
            └ accepted  ⇒ persist + outbox + audit (one tx, 032ea §5 step 7)
  → 303 /account/profile?saved=<group>   (PRG)
```

**No step-up** for ordinary save — `022a` §B2: *"No A13 step-up for ordinary save in v1 (F15)."*
**`app_metadata` is unreachable** by construction (D-E4): `UpdateProfile` never names the bag's
sibling and `AccountProfile` carries no such field.

**States**: loading = `a-skeleton` rows; empty = all admin-managed ⇒ read-only profile with an
explanatory note (`022a` §B2 states row); error = per-field `a-field` + summary.

---

## 8. B3 — password change

`GET/POST /account/password`

```
GET   → readStepUp(r) → stepUpModal (033 pattern, account_backupcodes.go:151)
          Action = ActionPasswordChange, resume = /account/password
        → render AccountPasswordPage{New, Confirm fields, Hint, Summary}
POST  → sameOrigin → Resolve (nil ⇒ 403, fault ⇒ 500)
      → StepUp.Check(ActionPasswordChange) ⇒ need ⇒ 303 ?stepup=password_change
      → new != confirm ⇒ 422 /password_confirm (values preserved)
      → len(new) < 15  ⇒ 422 /password with "Minimum 15 characters. No other rules."
      → UserWriter.SetPassword(tenant, region, subject, new)      // directory enforces tenants.password_policy
      → SessionWriter.RevokeAllOthers(subject, sess.ID)           // E24/A
      → audit authn.account.password_changed (in-tx, metadata-only)
      → 303 /account/password?changed=1  (PRG) → success Notice:
          "Password updated. Your other sessions were signed out."
```

**No current-password field** — `022a` §B3: *"`Form{new-password, confirm-new}` … re-authentication
is owned by **A13**, not re-collected here (F16)."* The A13 modal owns re-auth.

**Hint copy** is `022a`'s literal *"At least 12 characters; no composition rules, no rotation (NIST
800-63B-4)"* — but the number shown comes from `tenants.password_policy` when it differs from the
default (the wireframe's 12 is illustrative; the policy default is 15). **No composition nag, no
rotation, paste allowed** (NIST).

**Cancel** is `a-link` → `/account`.

---

## 9. B4 — sign-in identifiers (verify-before-change, E20/A)

`GET/POST /account/identifiers` + `POST /account/identifiers/confirm`

### 9.1 GET

1. Read the subject's identifiers. **No `UserReader` method carries them**, so `AccountProfile`
   is *not* the source — B4 reads through the new `AddIdentifier` sibling read. To avoid a third
   reader, `AccountProfile` is extended with `Identifiers []IdentifierRow` where

   ```go
   type IdentifierRow struct {
       Type     string `json:"type"`      // username | email | phone
       Value    string `json:"value"`     // masked in transit for phone; plain for email/username
       Verified bool   `json:"verified"`
       Enabled  bool   `json:"enabled"`   // in the tenant's enabled_identifier_types
   }
   ```
   (`032ea` `userreader.go` amendment — recorded in §11.)

2. Render current rows with `[ ✓ verified ]` / `[ pending ]` (`022a` §B4 N4), filtered by
   `enabled_identifier_types`, exactly-one-username enforced.
3. Render the change form for each enabled type + the anti-enumeration copy.

### 9.2 Change (POST `/account/identifiers`)

```
sameOrigin → Resolve → StepUp.Check(ActionEmailPhoneChange) ⇒ need ⇒ ?stepup=email_phone_change
→ parse typ + value → normalize/validate (directory vocabulary, 032a §8 Q3 @-guard for username)
→ UserWriter.AddIdentifier(tenant, region, subject, typ, value)
     ├ ErrIdentifierType / FieldError ⇒ 422 + FormSummary   ← validation, never enumeration
     └ ok | ErrIdentifierTaken ⇒ ONE exit, byte-identical  (032ea §8 Q5 A — D-E6's sibling rule)
            303 /account/identifiers?pending=<typ>   same status + Location + body
            ├ ok     ⇒ issue purpose='identifier_change' code (032eb §6)
            │          notify(Type:"identifier_change", Body: code+link)
            │          audit authn.account.identifier_added
            └ taken  ⇒ run the SAME code-hashing work as a decoy (no row written — the
                       `loginverify.equalize` posture, 032ea §6.3)
                       notify(Type:"identifier_change",
                              Body:"This <typ> is already in use on another account.")
                       NO audit row — nothing was added, and an admin reading the log
                       must see what actually happened
```

**Why the email may differ while the response may not (§8 Q5 A):** uniformity governs the **HTTP
response**, which is what an attacker can read. The **notification** goes to whoever actually owns
the address — which is the caller in the overwhelmingly common case (re-adding an address they
already hold) and a stranger in the enumeration case. So the caller learns *"already in use"*
without an attacker, who never receives that mail, learning anything. The `ReauthLimiter` bound
(`tenant‖subject`, §9.4) keeps a taken branch from becoming a mail-bomb relay.

The **pending region** renders the new value with *"— old stays valid"* — it is simply the
`verified=false` row from §9.1, so no extra state exists.

### 9.3 Confirm (POST `/account/identifiers/confirm`)

```
parse typ + code → consume the purpose='identifier_change' code (032eb §6 Consume, same
  ErrCodeInvalid single sentinel, same uniform "expired or already used" copy)
→ UserWriter.ApplyIdentifierChange(tenant, region, subject, typ)
     → one tx: new row verified=true, OLD ROW DELETED, outbox + audit
→ Notifier.Notify(Type:"identifier_changed", Body:"Your <typ> was changed. …")
     — sent to the REMOVED value (022a §B4 "notify the old")
→ SessionWriter.RevokeAllOthers(subject, sess.ID)   ← 022a §B4 "invalidate other sessions"
→ 303 /account/identifiers?changed=<typ>  (PRG)
```

**Why `RevokeAllOthers` and not `GlobalRevoker`:** the user is *here*, on a verified session, and
`022a` §B4 says "invalidate other **sessions**" — `RevokeAllOthers(subject, sess.ID)` keeps the
device they are using. A full `RevokeAllForSubject` would log them out mid-flow.

### 9.4 Failure and abuse posture

- Every branch answers with the same shape — **§8 Q5 A, answered 2026-11-11**: *taken* and *free*
  both exit `303 ?pending=` with an identical body, so **stranger vs free is no longer
  distinguishable by status, location, body or timing** (the decoy code-hash equalises the last
  one). The **Open** flag this bullet carried — `200 + hedge` vs `303 ?pending=` — is **closed by
  `032ea` §8 Q5**, which resolved the shared root cause (D-E6 vs immediate action) once for both
  endpoints. Residual: a caller who *follows* the redirect still lands on the same `?pending=`
  page either way, so unlike A6 there is **no redirect oracle here at all**. Audit stays truthful —
  the taken branch writes no `identifier_added` row, because uniformity is a response property,
  not a licence to falsify the log.
- `AddIdentifier` is rate-limited by the **existing `ReauthLimiter`** (key `tenant‖subject`) — no
  fourth limiter instance.
- A `username` change is offered only when `enabled_identifier_types` contains it; exactly-one is
  enforced by `ux_identifiers_one_username` and surfaced as `ErrIdentifierTaken`.

---

## 10. B5 — passkeys

`GET/POST /account/passkeys`, `POST /account/passkeys/rename`, `POST /account/passkeys/remove`

### 10.1 GET

1. `Passkeys.ListCredentials(tenant, subject)` → rows: `Label` (fallback `AAGUIDName`, then
   *"Passkey"*), `Source` (from `Transports`/`attachment`), `CreatedAt`, `LastUsedAt`.
2. Cap guard: `Effective` → `authn.webauthn.credential_max` (default 10, `026d`); at the cap the
   `Create a passkey` button renders `Disabled` with *"Limit reached (N of N). Remove one to add
   another."*
3. Lock-out guard (E22/A): compute `remaining factors = len(passkeys) + (TOTPStatus.Enabled) +
   HasBackupCodes`. If `remaining <= 1`, render the `!` strip *"Removing your last passkey could
   lock you out. Add another method first. ([Add TOTP])"* — **the Remove button stays enabled**.
4. `deriver.Enabled()` false (or `Deps.Passkeys == nil`) ⇒ the create CTA is disabled with an
   explanation; rows still render read-only.
5. Empty ⇒ `a-empty-state` *"No passkeys yet"* + `Create a passkey`.

### 10.2 Create (step-up, then the shipped ceremony)

`Create a passkey` → `?stepup=passkey_add` (E19's machinery) → on success the button's `data-a-*`
hook (the existing `ui.js` pattern) drives `POST /webauthn/registration/begin` →
`finish` → reload `/account/passkeys`. **No new ceremony code** (E23/A).

### 10.3 Rename / Remove (POST)

```
rename:  sameOrigin → Resolve → NO step-up (022b §B5: "Rename (no step-up, v1)")
         → Passkeys.RenameCredential(tenant, subject, id, label)  (trim, ≤64 runes)
         → 303 /account/passkeys?renamed=1   (PRG)

remove:  sameOrigin → Resolve → StepUp.Check(ActionPasskeyRemove) ⇒ need ⇒ ?stepup=passkey_remove
         → a-confirm-dialog ("Remove 'MacBook Pro'? Cancel is default focus")
         → lock-out strip already rendered on GET (warn, not block — E22/A)
         → Passkeys.RemoveCredential(tenant, rpID, subject, id)
              ├ existed=false ⇒ 303 ?error=not_found
              └ ok ⇒ audit authn.webauthn.removed (026c's taxonomy) + 303 ?removed=1  (PRG)
```

`rpID` comes from the same deriver the ceremonies use — never from the request.

**Remove failure restores the row**: an error path answers `?error=remove_failed` and the GET
re-renders the full list (the row was never optimistically deleted).

---

## 11. Step-up titles, nav, defaults

| Item | Value |
| --- | --- |
| `stepUpTitles` additions | `ActionPasswordChange: "before changing your password"` · `ActionEmailPhoneChange: "before changing your sign-in identifiers"` · `ActionPasskeyAdd: "before adding a passkey"` · `ActionPasskeyRemove: "before removing a passkey"` — each renders as `"Confirm it's you " + title` (`stepup.go:143`). |
| `accountNavItems()` append | **Profile, Password, Identifiers, Passkeys** — appended *before* the existing Authenticator/Backup codes rows so the nav order matches `019` §5.3; `aria-current` is set by `accountPage`. Sessions / Connected apps / Danger zone are `032ed`'s. |
| Step-up freshness | `stepUpFreshness = 5 * time.Minute` (unchanged, `033` D12; D-E10 keeps it fixed). |
| Rate limits | B4 change → existing `ReauthLimiter` (`tenant‖subject`). No new limiter instance anywhere in this doc. |
| `credential_max` | default `10`, fail-closed to the default when unset (`026d` — already registered). |
| PII | B4's notify body carries the identifier (it is the recipient's own address); audit payloads are metadata-only and never carry attribute values or the identifier. |
| `app_metadata` | unreachable on every route in this doc (D-E4). |

**Carry-forward recorded for the critic:** `ActionTOTPSetup` is declared and is in
`DefaultStepUpChecker`'s switch (`stepup.go:59-60`) but has **no `stepUpTitles` row and no caller**
— only `ActionTOTPDisable` and `ActionBackupCodesRegen` are gated today
(`account_authenticator.go:188`, `account_backupcodes.go:85`). B6 *setup* is therefore ungated.
That is `033`'s scope (B6), not this doc's; it is noted here so the independent critic can judge
whether it is a defect to raise with the user rather than silently fixed in `032ec`.

---

## 12. Test plan (enumerated)

### Unit (`modules/authn/internal/flows/account_*_test.go`)

| id | Assertion |
| --- | --- |
| **U1** | B1 renders the identity line from `AccountProfile`; a `Status` of `disabled` renders the disabled marker, never raw user text (XSS: `Name` containing `<script>` renders escaped). |
| **U2** | B1: each posture reader failing independently ⇒ that row renders `a-alert` + retry and **the other four rows still render**; the hub never blanks (E17/A). |
| **U3** | B2 renders one `<form>` per group, each with its own `Save`/`Cancel` (E18/A). |
| **U4** | B2 renders `writable_by=none` attributes as static text **with the reason** and **no input control** (O4). |
| **U5** | B2 read-only identifiers render the `[ Change in Identifiers → ]` link and no editable input (N9). |
| **U6** | B2 POST with a `fieldErr` ⇒ 422, `FormSummary` carries the pointer, submitted values preserved (secrets excluded). |
| **U7** | B2 POST never names `app_metadata` — a reflection assertion on the request type. |
| **U8** | B3 GET without fresh auth ⇒ the A13 modal renders with `ActionPasswordChange` and the form is behind it (E19/A). |
| **U9** | B3 `new != confirm` ⇒ 422 `/password_confirm`; `len < 15` ⇒ 422 `/password` with the NIST copy. |
| **U10** | B3 success ⇒ `RevokeAllOthers(subject, currentID)` called exactly once and the success Notice names the side-effect (E24/A). |
| **U11** | B3 has **no** current-password field — reflection over the page type. |
| **U12** | B4 change with a fresh session ⇒ `AddIdentifier` called; without ⇒ redirected to `?stepup=email_phone_change` and `AddIdentifier` never called. |
| **U13** *(final — `032ea` §8 Q5 = A)* | B4 `ErrIdentifierTaken` ⇒ **identical to success**: HTTP `303`, `Location: /account/identifiers?pending=<typ>`, empty body, no code row persisted, no `identifier_added` audit — while `Notify` **is** called on both branches (decoy hash on taken) so timing matches. Assert the two responses are byte-equal outside the session cookie. |
| **U14** | B4 pending region renders the `verified=false` row with *"— old stays valid"* and the old row is still listed as verified. |
| **U15** | B4 confirm with an invalid code ⇒ the single uniform "expired or already used" copy (shared with `032eb` U15). |
| **U16** | B5 remove without step-up ⇒ redirect, `RemoveCredential` never called. |
| **U17** | B5 lock-out strip renders when `remaining == 1` and the Remove button is **still enabled** (E22/A); with **zero** passkeys the strip does **not** render — the copy warns about *removing the last passkey*, which is meaningless when there is none to remove (**C18**). |
| **U18** | B5 at `credential_max` ⇒ create CTA disabled with the cap copy; below the cap ⇒ enabled. |
| **U19** | B5 label fallback: empty `Label` ⇒ `AAGUIDName`; empty `AAGUIDName` ⇒ `"Passkey"`. |
| **U20** | `RenameCredential` trims and rejects >64 runes with a `FieldError`, never truncating silently. |
| **U21** | The `032ea` Q5 registration identifier (unverified, but the canonical email) is **not** a pending change: it renders the `pending` badge but **no** confirmation form and **no** "old stays valid" note (`pendingChange`, **C13**). |
| **U22** | A directory `FieldError` on `/identifier_value` is re-anchored onto the failing type's control: the 422 renders the message **inline** (`id="<type>-error"`), the summary never links at a non-existent anchor, and no code is issued (`identifierFieldErrors`, **C16**). |

### Integration (`account_integration_test.go`, `//go:build integration`)

| id | Assertion |
| --- | --- |
| **I1** | A7/B2 round-trip: submit a schema-valid value ⇒ `user_metadata` contains it; submit an out-of-schema value ⇒ 422 and `user_metadata` **byte-identical** to before. |
| **I2** | B1 `Account` returns the real identity line + `PasswordSet` flips false → true after B3. |
| **I3** | B3: old password stops verifying and the new one verifies (`CredentialVerifier`); `RevokeAllOthers` left exactly the current session active. |
| **I4** | B3 policy failure (weak password) ⇒ **no** password row changed and **no** session revoked (single tx / ordering proof). |
| **I5** | B4 full round-trip: `AddIdentifier` ⇒ two rows for the subject (old verified, new not) and **the old identifier still resolves** through `IdentifierResolver`. |
| **I6** | B4 confirm ⇒ new row `verified=true`, old row **gone**, `authn.account.identifier_applied` audited once. |
| **I7** | B4 `AddIdentifier` on a value owned by another user ⇒ `ErrIdentifierTaken`, zero rows written. |
| **I8** | B4 `AddIdentifier` with a type outside `enabled_identifier_types` ⇒ `ErrIdentifierType`. |
| **I9** | B5 list shows the `000013` label after rename; rename is scoped to the subject (another subject's credential id ⇒ `(false, nil)`). |
| **I10** | B5 remove ⇒ row gone, `remaining` correct, `authn.webauthn.removed` audited once; a second remove ⇒ `existed=false`. |
| **I11** | B5 remove is rejected cross-tenant (RLS) — a second tenant's context cannot delete it. |
| **I12** | Migration replay `000013` up → down → up green, and pre-existing credentials still list with `Label == ""`. |
| **I13** | B2 with an all-admin schema ⇒ read-only profile + explanatory note, no save button, zero POSTs accepted. |
| **I14** | Nav: every item `accountNavItems()` returns resolves to a live route (no dead links, `033` D11). |
| **I15** | **Username** change is a genuine two-row pending change (user decision 2026-11-18, option C / **C11**): the verified username survives the pending window (the two partial indexes of directory `000011` replace `ux_identifiers_one_username`), the old value still resolves through `IdentifierResolver`, the confirm promotes the new one and deletes the old (exactly one verified username), and the canonical `users.email` column is **unchanged**. |

### Migration replay

`000013_authn_passkey_label` up → down → up (I12). `000012` is `032eb`'s. Two more land with this
slice (**C11**/**C14**): `000014_authn_identifier_change` (the purpose column on
`authn.recovery_codes`) and, on the **directory** side, `000011_pending_username` (drops
`ux_identifiers_one_username`, adds the verified/unverified partial indexes that make a two-row
username change possible). Both replay up → down → up in
`cmd/asmita/internal/migrate/{authn,migrate}_integration_test.go`.

---

## 13. Verify record

| Check | Command | Result | When |
| --- | --- | --- | --- |
| build + vet + lint + boundary + unit | `PATH="$PATH:$(go env GOPATH)/bin" make check` | **exit 0** — 37 packages built/vetted, `golangci-lint` 0 issues, boundary test green, all unit suites `ok` (0 FAIL) | 2026-11-18 |
| integration (DSN trio) | `make test-integration` | **exit 0** — 45 packages, 0 FAIL; `cmd/asmita` re-run with `-count=1`: `ok … 47.9s` | 2026-11-18 |
| docs links | `make docs-links` | **exit 0** — 484 links (class L 193, class C 291) | 2026-11-18 |
| M2.5 *Done when* proof | A7 then B2: an out-of-schema value is rejected **by the server** with the field named; a valid one lands in `user_metadata` | **PASS** — **I1** (A7/B2 round-trip, bag byte-identical on rejection) + live walk: `department=Platform` → `303 ?saved=additional`, `user_metadata={"department":"Platform"}`; a 33-char value → **422** with the message inline on `id="department-error"`, summary anchored at `#department`, stored bag unchanged | 2026-11-18 |
| B4 proof | change an email → old still logs in → confirm → old gone, new verified, other sessions signed out | **PASS** — **I5/I6** (email two-row + confirm + `identifier_applied` audited once) and **I15** (the same for a **username**, plus `users.email` untouched); live walk: `POST /account/identifiers` → `303 ?pending=email`, mail to the **new** address carrying `4A63-QQPP`, confirm → `303 ?changed=email`, exactly one verified row, old gone, canonical column moved; a username change mailed its code to the **current** email (`MRG6-CEK9`) and promoted the same way | 2026-11-18 |
| B5 proof | rename / remove / cap / lock-out | **PASS** — **I9–I12** (label column, subject scoping, remove + `authn.webauthn.removed`, cross-tenant RLS, migration replay) + **U16–U20**; live walk: `GET /account/passkeys` renders the unavailable notice, the empty state, and **no** lock-out strip (C18) | 2026-11-18 |

**Live walk (real binary, real Postgres, real Mailpit), 2026-11-18.** Tenant `walk` seeded with
`asmita seed-oidc-conformance`, `login_policy.enabled_identifier_types = ["username","email"]`, and a
two-attribute schema published through `POST /admin/v1/attribute-schema` (`department` self-writable,
`employee_number` admin-only with `readable_by: self`). Then, over HTTP against
`HTTP_ADDR=127.0.0.1:8099` with `NOTIFIER_TRANSPORT=smtp` → Mailpit:

1. `GET /t/walk/register` → **200**, A6 with `name`/`email`/`method`/`password`/`confirm`.
2. `POST /t/walk/register` → **303** `…/register/profile` + session cookie.
3. `GET …/register/profile` → **200**, exactly the schema's self-writable `department` row (the
   admin-only attribute is not collected).
4. `POST …/register/profile` (`department=Platform`) → **303** `/t/walk/account`.
5. **B1** `GET /account` → **200**: identity line (`Walk Person`, `active`), `Email`/`Region`
   rows, posture rows `Password set · Authenticator off · Passkeys none · Backup codes none ·
   Active sessions 1`, and the six panels.
6. **B2** `GET /account/profile` → **200**: "Managed by your administrator" group renders
   `employee_number` read-only; the `name` group and the `department` group each carry their own
   Save/Cancel; the sign-in identifiers row is read-only with the `Change in identifiers` link.
   `POST group=name name=…` → **303 ?saved=name**, `users.name` updated, audit
   `{"field":"name"}` with **no value** (C10).
7. **B3** `GET /account/password` → **200**, the change form directly (the registration session is
   inside the 5-minute step-up freshness window, so no A13 modal) with the policy-sourced
   `Minimum 15 characters. No other rules.` hint (C2/C17).
8. **B4** `GET /account/identifiers` → **200**: current `email` row (`pending` badge), a
   `Change Username` form ("code to your email address") and a `Change Email address` form ("code
   to the new address"), no phone form. `POST type=email value=…` → **303 ?pending=email**; the
   pending panel renders the new value and the code form; Mailpit carries
   `Your confirmation code: 4A63-QQPP` to the **new** address; `POST …/confirm` → **303
   ?changed=email**; the current row is the new value with the `verified` badge and the notice
   `Your sign-in identifier was changed.`. Audit + outbox are metadata-only
   (`authn.account.identifier_added {identifier_type: email}`,
   `user.update {field: identifier, pending: true}`,
   `authn.account.identifier_applied {identifier_type: email, removed: false}`) and the canonical
   `users.email` column follows the promotion. A username change then mailed its code to the
   current email and confirmed to `?changed=username`.
9. **B5** `GET /account/passkeys` → **200**: `Passkeys aren't available for this account yet.` +
   `No passkeys yet`, and no lock-out strip.

The one behaviour the live walk changed: **C18** (the strip rendered on a zero-passkey page).
Everything else matched the design on first run.

## 14. Corrections & deviations

| # | Item | Disposition |
| --- | --- | --- |
| **C1** | **ASVS 5.0 V7.2.4** also asks for *rotation of the current* session id on password change; B3 does `RevokeAllOthers` only (E24/A) | **Accepted gap**, recorded — rotation needs a `SessionWriter.Rotate` seam the wireframe does not draw. Revisit with M3.3/M6.4. |
| **C2** | `022a` §B3's hint says *"At least 12 characters"*; the shipped default policy floor is **15** | Render the number **from `tenants.password_policy`**, not the wireframe's illustrative 12; the "no composition rules, no rotation" wording is kept verbatim. |
| **C3** | `AccountProfile` gains `Identifiers []IdentifierRow` (§9.1) — an amendment to `032ea` §4.3 | Applied to `032ea` in the same change; recorded in `032ea` §11. |
| **C4** | `ActionTOTPSetup` is ungated (§11 carry-forward) | **Not fixed here** — B6 is outside B1–B5. Surfaced as **`032ed` §18 Q5** (the step-up-titles doc) rather than silently patched. **Resolved 2026-11-19:** `032ed` answered **Q5 = A** and built both halves — the `stepUpTitles[ActionTOTPSetup]` row and the `StepUp.Check(ActionTOTPSetup)` gate in `authenticatorVerifyPOST` (`032ed` §12, `033` §5.7 built note), so this row now names a shipped outcome, not an open question. |
| **C5** | B4's pending window is usable for login while `require_verified_identifier=false` (E20) | **Accepted**, consistent with D-E5; the key (registered in `032ea`) closes it per-tenant. |
| **C6** | §9.2 originally answered `ErrIdentifierTaken` with `200 + hedge` and success with `303 ?pending=` — contradicting §9.4's own uniformity claim and probe **P2** | **Fixed by answering `032ea` §8 Q5 = A (2026-11-11)**, since both endpoints share one root cause (D-E6 vs immediate action). §9.2 rewritten to a single byte-identical exit with a decoy code-hash; §9.4's **Open** flag closed; **U13** finalised; **P3**'s taxonomy line updated; the *"already in use"* truth now travels in the `Notify` body, and the taken branch still writes no `identifier_added` audit row. See `032ea` §8 Q5 for the full rationale and the honest residual boundary. |

### Build decisions (recorded 2026-11-18, during the build — no design change)

| # | Item | Disposition |
| --- | --- | --- |
| **C7** | `Deps` naming: §3/§4.1 named the B5 seam `Passkeys` while `032ea`'s A8 gate already owned that name | **Renamed** the gate to `Deps.PasskeyGate` and gave `Deps.Passkeys Passkeys` to the B5 management seam (§4.1). A8's wiring is unchanged; the build compiles against both names as intended. |
| **C8** | §10 needs the tenant RP-ID and the session writer; §4 listed neither | Added `Deps.RPID func(ctx) (string, error)` (the memoised per-tenant `Deriver`, `026a`) and `Deps.SessionRead contract.SessionReader`. `Deps.Revoker contract.SessionWriter` is wired to `store.SessionWriter()` — **not** `*session.Store`, which is only the reader. |
| **C9** | §9.2/§9.3 reference a code engine and an audit writer without naming them | Added `Deps.IdentifierCodes` (issue / notify-taken / apply), `Deps.AccountIdentifiersURL func(ctx) string` (issuer-derived, so the mailed link is absolute) and `Deps.AccountAudit`, implemented by `*recovery.Service` — the same sealed code store `032eb` shipped, now purpose-scoped (`identifier_change`). |
| **C10** | §7 drew B2's `name` row read-only, but `022a` §B2 (and the M2.5 *Done when*) require a profile the user can actually correct | **User decision 2026-11-18 (option A):** `UserWriter.UpdateName(ctx, tenantID, region, subject, name)` — one tx → `store.UpdateUser(UserPatch{Name})` → outbox `iam.v1.user.updated` + audit `user.update` with `{"field":"name"}` and **no value**. No migration, no new dependency; §7 amended. |
| **C11** | §9.4 said a username collision is *surfaced as `ErrIdentifierTaken`* — i.e. a username could never be changed | **User decision 2026-11-18 (option C):** a username change is a **genuine two-row pending change**. Directory migration `000011_pending_username` drops `ux_identifiers_one_username` and adds two partial unique indexes (one `WHERE verified`, one `WHERE NOT verified`); `AddPendingTx` clears only the subject's **unverified** row of that type; `PromoteTx` deletes the verified predecessor and promotes the pending row in the same tx. Overrides §9.4's wording; proven by **I15**. |
| **C12** | §9.2 said the code goes to "the new value" — impossible for a username or phone | **User decision 2026-11-18:** the code goes to the **new value when it is an email**, otherwise to the subject's **current email** (verified preferred, else the unverified registration identifier). A subject with **no** email identifier sees only the email form, and the username/phone forms are replaced by `identifiersNoEmailCopy`. |
| **C13** | §9.1's "pending" region did not say what counts as pending | `pendingChange(row, acct)` = every unverified row **except** the canonical email (the `032ea` Q5 registration identifier). That row keeps its `pending` badge but offers **no** confirm form and **no** "old stays valid" note, because no code was ever issued for it and it has no predecessor. **U21**. |
| **C14** | §9.1 rendered a row per identifier, including types the tenant has disabled | Current rows and pending blocks are filtered by `login_policy.enabled_identifier_types` through `enabledIdentifiers(rows)` (§9.1 step 2), which is also what makes `IdentifierRow.Enabled` load-bearing rather than dead. **U12/U13** fixtures carry `Enabled: true`. |
| **C15** | §9.1's pending region copy ("your current identifier keeps working") is false for a **first** identifier of a type | Pending panel copy is `We've sent a confirmation code. Enter it below to finish the change.`, and the panel now renders the **pending value** so the user can see what they are confirming. |
| **C16** | A directory `FieldError` on `/identifier_value` had no anchor on B4 | `identifierFieldErrors(typ, errs)` re-anchors it onto the type's field id (the same trim `passwordFieldErrors` does for `/password` → `new_password`), so the 422 renders inline and the summary links at a real anchor. **U22**. |
| **C17** | §8 said a rejected password re-render preserves the submitted values | **Deliberate deviation:** B3 never re-renders password values (a 422 re-renders empty fields). The password verdict itself is delegated to the directory's policy authority — `flows` keeps no second copy of the rules — and `passwordFieldErrors` re-anchors `/password` → `new_password` so the message lands on the control the user sees. **U9**. |
| **C18** | §10.1 step 3 gated the lock-out strip on `remaining <= 1`, which also matches **zero** passkeys | The strip renders only when at least one passkey exists (`count > 0`): its copy warns about *removing the last passkey*, which is meaningless on a page with none. Found by the live walk; **U17** gained the zero-passkey sub-case. |
| **C19** | §10.3 said an over-long label is a `FieldError`; the UI had no way to bound the input, and a step-up render error could double-write | `ui.Input.MaxLength` emits `maxlength` (`020b` **amendment A8**); `webauthn.ErrLabelTooLong` maps to `?error=label_too_long`; `passkeyCreate` returns `bool` so a failed modal render stops the handler before it writes a second response. |
| **C20** | E20/C5 say the pending window stays usable for login while `require_verified_identifier=false` | Recorded precisely: `IdentifierResolver.Lookup` does **not** filter on `verified`, so a **pending** value resolves too until the per-tenant key lands (registered in `032ea`). Not a new gap — the same key closes both. |
| **C21** | The live walk needed `login_policy` changed, and no surface writes it | **Carried forward to M5.1** (tenant settings): `directory.tenants.login_policy` is SQL-only today. `032ec` reads it as the authority (C14) and does not add a writer. |
| **C22** | §9.1 shows values verbatim; phone numbers are PII | Accepted: B4 renders the owner's own values unmasked (the page is behind a verified session and the values are the subject's). Masking is a display policy with no decision behind it, so it is not invented here. |
| **C23** | The shared `mailpitText` helper keeps the **oldest** matching message, so a fixture address reused across runs picks up a stale code | I15 **purges Mailpit** first (`purgeMailpit`) instead of changing the shared helper's semantics for every other suite. Note for the next slice that reuses `itLoginIdentifier`. |

## 15. Independent critic record

### Round 1 — self-grill (`design-grill` answers 1–17 + §2b probes), 2026-11-11

**Verdict: APPROVED WITH CHANGES — one MAJOR is cross-posed as `032ea` §8 Q5 (same root cause);
no open BLOCKER.**

| Probe | Result | Finding |
| --- | --- | --- |
| **P1** tenancy/RLS execution trace | **PASS (by reference)** | §7 and §9 both run on the `032ea` §5 `beginTx` spine, which opens `tenancy.Begin`; §9.1's read goes through `UserReader.Account` on the same spine. No query on the bare pool. |
| **P2** branch equivalence (enumeration oracle) | **RESOLVED — `032ea` §8 Q5 answered A (2026-11-11), mirrored here** | Was FAIL: §9.2 answered *taken* with `200 + hedge` and *free* with `303 ?pending=` with no timing equalisation, so **stranger vs free** was distinguishable by status alone while §9.4 claimed uniformity. Note precisely what §9.4 *did* get right even then: *yours* and *a stranger's* were indistinguishable (both `ErrIdentifierTaken`) — the gap was only against a value nobody held. **Resolution:** both branches now exit `303 ?pending=` byte-identically with a decoy code-hash equalising timing; the divergence moved into the `Notify` body, which an attacker cannot read. **Correction C6.** |
| **P3** error taxonomy | **PASS** | `ErrIdentifierTaken` → uniform 303 `?pending=` (§8 Q5 A); `FieldError` → 422 + `FormSummary`; `ErrUserNotFound` → 404; anything else → 500 deny-closed. `ErrNoCredential` keeps the timing fix `032a` §8 Q4 landed (equal-duration reject). |
| **P4** call-site & test-feasibility | **PASS** | `AddIdentifier`/`ApplyIdentifierChange` ← §9.2/§9.3; `flows.Passkeys` ← B5; `IdentifierRow` ← §9.1 (defined in `032ea` §4.3, extended here). `ActionTOTPSetup`'s dangling switch row is **not** introduced by this doc — it pre-exists and is handed to `032ed` §18 Q5 rather than patched here. |
| **P5** read/write validation symmetry | **PASS (now stated upstream)** | The `@` username guard runs on write only (`032a` §8 Q3); reads return stored rows permissively. The explicit statement lives in `032ea` §7 and applies unchanged to B1/B2/B4 here. |
| **P6** reconciliation sweep | **PASS** | C1–C5 recorded; C4 handed to `032ed` §18 Q5; §16 lists `021a`/`021b`/`020b`/`020c`/`STRUCTURE` §5 + the HTML companion. |

**Answers 1–17:** why-preamble present · options for every decision (E17–E24) · implementation-ready
(verbatim `flows.Passkeys`, verbatim migration `000013`, verbatim `AddIdentifier`/
`ApplyIdentifierChange`, enumerated test plan) · §10 verify record · §14 corrections · §16
same-change docs · **no new Go dependency** · module boundary held (`directory/contract` is the
only cross-module surface; `flows` never touches a directory table).

### Round 2 — independent critic (`design-critic` agent), 2026-11-11

**Verdict: REWORK (set-level) → both findings for this doc applied; no re-grill needed here.**

| # | Sev | Finding | Disposition |
| --- | --- | --- | --- |
| **F6** | **MINOR** | `ErrIdentifierTaken` / `ErrIdentifierType` / `ErrNoPending` appear only in doc comments yet are asserted by tests (`:530`, `:549`, `:550`) — the implementer would have to invent the sentinel strings. `032ea` declared its equivalent verbatim; these three did not. | **Applied.** §4.2 now carries all three `var` blocks verbatim, appended to the same `userwriter.go` as `ErrEmailTaken`, each with the reason it is a single sentinel (D-E6 for `ErrIdentifierTaken`). |
| **F9** | **MINOR** | No `outbox.Subject*` pinned for `AddIdentifier`/`ApplyIdentifierChange`. | **Applied.** §4.2 adds a pinning table: both ⇒ `action="user.update"` / `outbox.SubjectUserUpdated`, with payloads that carry `identifier_type` and a `removed` **bool** — never the identifier value, which is PII (STRUCTURE rule 7). |
| — | — | The set-level **P2** finding (B4's `200 + hedge` vs `303 ?pending=`) was raised in round 1 and cross-posed as **`032ea` §8 Q5**; the critic accepted that disposition rather than duplicating it. | unchanged |

**Probes after correction:** P1 PASS · P2 → `032ea` §8 Q5 · P3 PASS · P4 PASS (F6 cleared) ·
P5 PASS · P6 PASS.

### Round 3 — implementation critic (in-session), 2026-11-18

The `implementation-critic` subagent was unavailable (provider usage limit), so the review ran
**in-session** at the user's standing choice. Cold read of every `032ec` file: the four `flows`
files, `users/service.go` + `readmodel.go`, `identifiers/store.go`, `recovery/{service,store}.go`,
`webauthn/store.go`, `authn/authn.go`, `libs/ui/{pages,components}.go` + the B1–B5 templates,
`static/ui.js`, `components/forms.html`, the three migrations, and the test suites.

**Verdict: APPROVED WITH CHANGES** — 8 findings, all applied.

| # | Sev | Finding (`file:line`) | Disposition |
| --- | --- | --- | --- |
| **F1** | MINOR | `account_identifiers.go` — an unverified row that is the canonical email still rendered a confirm form (nothing ever issued a code for it) | **Applied:** `pendingChange` + **U21** (`TestIdentifiersRegistrationRowIsNotAPendingChange`), recorded as **C13**. |
| **F2** | MINOR | `IdentifierRow.Enabled` was written but never read: a type the tenant disabled still rendered a current row and a pending block | **Applied:** `enabledIdentifiers` filters both (§9.1 step 2), recorded as **C14**. |
| **F3** | MINOR | The pending panel's copy claimed *"Your current {{.Type}} keeps working"* — false for a first identifier of that type — and the panel never showed the pending **value** | **Applied:** copy reworded and `{{.Value}}` rendered, recorded as **C15**. |
| **F4** | MINOR | `passkeyCreate` wrote the response and then the caller could write a second one when the step-up modal failed to render | **Applied:** returns `bool`; the handler stops, recorded as **C19**. |
| **F5** | MINOR | A directory `FieldError` on `/identifier_value` rendered a summary entry pointing at an anchor no control carried | **Applied:** `identifierFieldErrors` + **U22**, recorded as **C16**. |
| **F6** | MINOR | The `Revoker` seam comment claimed both pages report a failed revocation; B4's notice copy is fixed, so it only logs | **Applied:** comment corrected (`interfaces.go`) to say exactly that. |
| **F7** | MINOR | `pendingChange` was written as `!(a && b)`, which staticcheck rewrites | **Applied:** De Morgan form; `make check` green. |
| **F8** | MINOR | B5's lock-out strip rendered on a page with zero passkeys (surfaced by the live walk, not the read) | **Applied:** `count > 0` guard + the **U17** sub-case, recorded as **C18**. |

**Examined and rejected as non-findings** (with the evidence): the confirm-password row uses
`a-input` rather than `a-password` (matches the shipped A12 precedent in `recover.go`); B5's
lock-out strip on a *one*-passkey page is the design's own E22/A behaviour; phone values are not
masked (the owner is looking at their own values — **C22**); renaming is not gated on
`PasskeyGate.Enabled` because it is a label-only write that needs no RP; `PromoteTx`'s
canonical-column move is performed by `users.ApplyIdentifierChange` for email only (correct — a
username never moves `users.email`, proven by **I15**); cross-type identifier collisions are
structurally impossible (`@`-usernames are rejected on write, `032a` §8 Q3).

## 16. Same-change docs

- `modules/authn/README.md` — `/account/{profile,password,identifiers,passkeys}`, the four
  step-up titles, migrations `000013`/`000014`, the `Passkeys`/`PasskeyGate` split, the
  identifier-change code purpose.
- `modules/directory/README.md` — `UserReader.Account`, `UserWriter.AddIdentifier`/
  `ApplyIdentifierChange`/`UpdateName`, migration `000011_pending_username` and the two partial
  username indexes.
- `032ea` §4.3 amendment (`Identifiers []IdentifierRow`) + §11 record.
- `020b` **amendment A8** — `ui.Input.MaxLength` (C19).
- `022a` §B3 — deviation note for C2 (policy-sourced length copy) and C17 (no password values
  re-rendered after a 422).
- `022a` §B4 — **deviation (C6 / `032ea` §8 Q5 A):** the drawn `200 + "If that address is
  available, we've sent a confirmation link."` hedge is **not rendered**; both branches leave with
  the identical `303 ?pending=`, and the truth is carried by the notification to whoever owns the
  address instead. Also **C12** (a username/phone code goes to the current email) and **C13**
  (the registration identifier is not a pending change).
- `022b` §B5 — no deviation (rename ships, E21/A); C18 records the zero-passkey guard.
- `STRUCTURE.md` §5 — no new dependency this slice.
- HTML companion: `032ec-account-centre.html`.
