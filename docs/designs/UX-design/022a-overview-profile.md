# 022a — Overview & profile wireframes (UX.3, pages B1–B4)

> **Status**: `APPROVED` (user approved 2026-10-20). Wireframes drawn (B1–B4); grilled (r1–r10, §8 of parent).
> **Parent**: [`022-auth-self-service-wireframes.md`](022-auth-self-service-wireframes.md) — read
> §3–§7 first (the account-center model, render contract, state triad, step-up, confirmations and
> standards all live there).
> **Pages**: B1, B2, B3, B4 · **Feeds**: `M2.5` (B1–B4), `M1.3`/`M3.4` (B2 render/redact),
> `M1.4` (B3 policy), S4b/`032eb` (B4 delivery — substrate **built**, `034b` §3.7 C10), `D017`/`M3.2` (step-up policy).
> **Research**: `R` §1 (hub), §2 (profile/schema), §3 (password), §4 (identifiers).

All wireframes are drawn **inside the account shell** (`020c` §3.3: top bar product · user menu ·
sign out; left nav; single `48rem` content column) and use **tokens only** for text/controls. Tenant
branding is Layer 1 + opt-in Layer 2 custom CSS, scoped so it never restyles a security control
(constraint 5).

---

## 0. Why we're building this

### Problem statement

The four pages a signed-in user hits first — the account overview/security hub (B1), the schema-driven
profile (B2), password change (B3) and identifier change (B4) — have no wireframe. B1 must decide how
state is shown before controls; B2 must honour the `M1.3` attribute schema's editable/read-only/hidden
model and the `user_metadata`/`app_metadata` trust split; B3 and B4 are the two highest-risk change
surfaces (a stolen session must not be able to silently change a password or an email). Without a
design, each of these is improvised.

### Value

Fixing the hub + profile + credential/identifier change interaction once — a **status-before-controls**
hub, a **schema-driven** profile with per-attribute state, **step-up + NIST-conformant** password
change, and **verify-before-change** identifiers — lets `M2.5` build against a reviewed contract and
bakes in the step-up and verify-before-change requirements that are expensive to retrofit.

### Criticality & priority

*Product*, part of `UX.3`, **now** — the design gate for the account-center surfaces feeding the `M2`
proof gate. Blast radius if wrong: a password/identifier change without re-auth or verification is a
**security defect** (session-riding account takeover); a profile render that leaks an admin-only
attribute is a **data-protection defect**. **Task id + Depends → Done when:** `UX.3` · `UX.0`, `UX.1`
→ *wireframes approved; feeds 2.5*. Design-only; parallel-safe with `UX.2`/`UX.4`/`UX.5`.

---

## B1 — Account overview / security hub

`GET /t/{tenant}/account` · owner `M2.5` · `019` §5.1 B1

**Purpose.** Landing page of the account center. Leads with **state, not controls** (I2): a summary
strip ("password set · MFA on · N passkeys · N active sessions") rendered *above* task-grouped panels
that link to B2–B10, with the danger zone visibly separated.

**Slots.** `Title` "Account" · `Summary` (health strip: password set / MFA on / passkey count / active
session count, each with a gap alert when missing) · task-grouped panels linking B2–B10 · separated
danger-zone link.

**Wireframe**

```
+------------------------------------------------------------------------+
| ◧ Acme IAM                                    alice ▾      Sign out     |  ← account shell top bar
+----------------------+-------------------------------------------------+
| Overview      (here) |  Account center                                  |  ← <h1> (shell Page.Title)
| Profile              |  ─────────────────────────────────────────────   |
| Password             |  +-- Account summary (a-attribute-list) ------+  |
| Identifiers          |  | Name      Alice Example                    |  |
| Passkeys             |  | Username  alice            [ ✓ verified ]  |  |
| Authenticator app    |  | Email     alice@acme.example [ ✓ verified ]|  |
| Backup codes         |  | Status    ● active  ·  region eu-central-1 |  |
| Sessions             |  +-------------------------------------------+  |
| Connected apps       |  +-- Security posture -----------------------+  |
|                      |  | Password          set                     |  |
|  ! Danger zone       |  | MFA               on (authenticator app)  |  |
|                      |  | Passkeys          2 registered            |  |
|                      |  | Backup codes      ! none yet — set up →   |  ← gap alert (text+icon, C7)
|                      |  | Active sessions   3                       |  |
|                      |  +-------------------------------------------+  |
|                      |  Manage                                          |
|                      |  [ Profile ] [ Password ] [ Identifiers ]        |
|                      |  [ Passkeys ] [ Authenticator app ] [ Backup ]   |
|                      |  [ Sessions ] [ Connected apps ]                 |
|                      |   Need help?  Contact your admin                 |  ← a-help-slot (fixed)
+----------------------+-------------------------------------------------+
```

**Slots.** `Summary` (health strip via `a-attribute-list`) · task-grouped `Card` panels linking B2–B10 · separated danger-zone link (only enabled when PEP/PDP permits B10) · fixed help slot. **No step-up / no confirmation on B1.**

**States (V2).** loading = panel `a-skeleton`s. empty = n/a (hub always renders). error = panel-level `a-alert` with retry; a failed panel never blanks the whole hub. Always-present `LiveRegion` (§5.1) announces HTMX swaps. No confirmations/step-up on B1.

---

## B2 — Profile (attributes view/edit per schema)

`GET/POST /t/{tenant}/account/profile` · owner `M2.5` + `M1.3`/`M3.4` · `019` §5.1 B2

**Purpose.** Render the tenant's compiled attribute schema (`M1.3`) as a form using **`a-attribute-list`** (F8). Per-attribute
**editable / read-only / hidden** state, the **user-editable vs trusted (`app_metadata`)** split
governing writability, grouped with per-group save + inline validation + live status region. **Identifier** fields (`login_policy.enabled_identifier_types`, e.g. email/phone/username) are shown **read-only** on B2 with a "[ Change in Identifiers → ]" link to B4, where change happens under verify-before-change (I5, N9); a `verified=false` identifier renders a **pending** indicator there (N4), not an editable field on B2. Server is the only validator.

**Slots.** `Title` "Profile" · `AttrSchema` (compiled fields, grouped; merged with synthesized fixed fields per 010/N9 — `name` editable, identifiers `email`/`username`/`phone` read-only with a B4 link; non-identifier schema attrs editable) · per-group `Form` + save · read-only attributes with reason · redacted attributes rendered `[hidden]` (M3.4) · `Notice` on save · `LiveRegion` for HTMX updates.

**Notes (N2, N9).** The design references consumer-defined interfaces at design level: `AttributeSchemaReader` (satisfied by directory adapter behind directory/contract seam, or authn consumer contract). `AttrField` is the minimal subset needed for rendering `a-attribute-list` (type, label, writability, required, sensitivity, group, value, verification state). Exact signatures deferred to M2.5 implementation.

**Wireframe**

```
+------------------------------------------------------------------------+
| ◧ Acme IAM                                    alice ▾      Sign out     |
+----------------------+-------------------------------------------------+
| Overview             |  Profile                                         |  ← <h1>
| Profile       (here) |  ─────────────────────────────────────────────   |
| Password             |  +-- Details (a-attribute-list, editable) ----+  |
| Identifiers          |  | Full name        [ Alice Example_________ ]|  |  ← synthesized fixed (name), editable
| Passkeys             |  | Username         alice                     |  |  ← synthesized fixed (identifier),
| Authenticator app    |  |                  [ Change in Identifiers →]|  |     read-only (changed via B4, I5)
| Backup codes         |  | Department       [ Engineering___________ ]|  |  ← schema attr
| Sessions             |  | Email            alice@acme.example        |  |  ← synthesized fixed (identifier),
| Connected apps       |  |                  [ Change in Identifiers →]|  |     read-only (changed via B4, I5)
|                      |  | Phone            +49 30 1234567            |  |  ← synthesized fixed (identifier),
|                      |  |                  [ Change in Identifiers →]|  |     read-only (changed via B4, I5)
|  ! Danger zone       |  | Locale           [ de-DE  v ]              |  |
|                      |  | (read-only) Tier  [ Gold ]  why?            |  |  ← admin-managed, reason
|                      |  +-------------------------------------------+  |
|                      |  [=== Save ===]   [ Cancel ]                      |  ← save per group (no step-up, F15)
|                      |   ✓ Profile saved.                                |  ← Notice via LiveRegion
|                      |   Need help?  Contact your admin                 |
+----------------------+-------------------------------------------------+
```

**Slots.** `AttrSchema` (schema fields + synthesized fixed fields email/name/username, N9) · per-group `Form` + save · read-only attributes with reason · redacted attributes `[hidden]` (`M3.4`) · `Notice` on save · always-present `LiveRegion`. Server is the only validator (`a-field` per-field errors, C4). **No A13 step-up for ordinary save in v1 (F15).**

**States (V2).** loading = form `a-skeleton` while schema compiles. empty = all admin-managed → read-only profile with explanatory note. error = per-field `a-field` errors + summary; server is the only validator. After save, changed fields reflect new values. `LiveRegion` announces changes.

---

## B3 — Password change

`GET/POST /t/{tenant}/account/password` · owner `M2.5` + `M1.4` · `019` §5.1 B3

**Purpose.** Change the account password behind **step-up** (A13, §6.1), with new+confirm entry,
length/blocklist check (`M1.4`, NIST 800-63B-4 — no composition rules, no rotation, paste allowed) and
a success state that names the session side-effects.

**Slots.** `Title` "Change password" · step-up trigger (opens A13); **fresh-step-up carrier** required (F7). · `Form{new-password, confirm-new, autocomplete:"new-password"}` (re-authentication is owned by **A13**, not re-collected here — F16) · success `Notice` stating **sign out all other sessions except current** (N8), with policy override possible. Submit button disabled during submit; value-bearing inputs stay enabled/`readonly` so they still serialize (§5.1, F19); `LiveRegion` announces progress.

**Wireframe**

```
+------------------------------------------------------------------------+
| ◧ Acme IAM                                    alice ▾      Sign out     |
+----------------------+-------------------------------------------------+
| Overview             |  Change password                                 |  ← <h1>
| Profile              |  ─────────────────────────────────────────────   |
| Password      (here) |  +-------------------------------------------+  |
| Identifiers          |  | New password                              |  |
| Passkeys             |  | [ ••••••••••••••••••••________ ]           |  |  ← paste allowed (NIST)
| Authenticator app    |  | At least 12 characters; no composition    |  |     policy hint (M1.4)
| Backup codes         |  | rules, no rotation (NIST 800-63B-4)       |  |
| Sessions             |  | Confirm new password                      |  |
| Connected apps       |  | [ ••••••••••••••••••••________ ]           |  |
|                      |  +-------------------------------------------+  |
|  ! Danger zone       |  [=== Change password ===]   [ Cancel ]           |
|                      |  ─────────────────────────────────────────       |
|                      |  ! New password is too short.                   |  ← a-form-summary (policy cat.)
|                      |   Need help?  Contact your admin                 |
+----------------------+-------------------------------------------------+
   (re-auth: A13 modal opens first — "Confirm it's you before changing your password")
```

**Slots.** `Form{new-password, confirm-new, autocomplete:"new-password"}` · A13 step-up trigger (fresh-step-up carrier, §6.1; **no current-password field here — A13 owns re-auth, F16**) · success `Notice` naming side-effect: **sign out all other sessions except current** (policy-overridable, N8) · `LiveRegion`.

**States (V2).** loading = submit busy. empty = n/a. error = generic step-up failure + policy-category error for new password (§5.3).

**Build deviations (`032ec`, built 2026-11-18).**

- **The length hint is policy-sourced, not the drawing's 12.** The wireframe's *"At least 12
  characters"* is illustrative; B3 renders the number from the tenant's `password_policy`
  (`Minimum 15 characters. No other rules.` on the shipped default). The "no composition rules, no
  rotation" wording is kept verbatim. `032ec` §14 **C2**.
- **A rejected password never re-renders the submitted values.** The drawing's F19 note (value-
  bearing inputs stay enabled/`readonly` so they serialize) is honoured *within* a submission, but
  a `422` re-renders the form **empty**: a password is not re-emitted into HTML. The policy verdict
  is delegated to the directory's `passwordpolicy` authority (`flows` keeps no second copy of the
  rules) and the `/password` field error is re-anchored onto the `new_password` control so the
  message lands inline. `032ec` §14 **C17**. Step-up still gates the page (A13) exactly as drawn.

---

## B4 — Identifiers (email / phone / username)

`GET/POST /t/{tenant}/account/identifiers` · owner `M2.5` · `019` §5.1 B4

**Purpose.** Change an identifier under the **verify-before-change** rule (§6.3, OWASP): step-up →
collect new value → verify the **new** value before it takes effect → visible **pending** state with
the old identifier still valid → apply → notify the old → invalidate other sessions. Managed per `login_policy.enabled_identifier_types`; exactly-one-username enforced; `verified=false` → pending (N4).

**Slots.** `Title` "Sign-in identifiers" · current identifier(s) with verification status (`IdentifierStore`, consumer-defined interface, design-level; exact signatures deferred to M2.5, N2) · step-up trigger (fresh-step-up carrier required, F7) · add/change `Form` · **pending** region (new value awaiting confirmation, old value still active) · anti-enumeration copy. Submit button disabled during submit (value-bearing inputs stay enabled/serialize, F19); `LiveRegion` announces progress.

**Wireframe**

```
+------------------------------------------------------------------------+
| ◧ Acme IAM                                    alice ▾      Sign out     |
+----------------------+-------------------------------------------------+
| Overview             |  Sign-in identifiers                             |  ← <h1>
| Profile              |  ─────────────────────────────────────────────   |
| Password             |  +-- Current (per login_policy) -------------+  |
| Identifiers   (here) |  | Username  alice              [ ✓ verified ]|  |  ← always-on
| Passkeys             |  | Email     alice@acme.example [ ✓ verified ]|  |
| Authenticator app    |  | Phone     —                  [ not set ]   |  |
| Backup codes         |  +-------------------------------------------+  |
| Sessions             |  +-- Change / add --------------------------+  |
| Connected apps       |  | New email                                |  |
|                      |  | [ alice.work@acme.example______________ ]  |  |
|  ! Danger zone       |  | [=== Send verification ===]                |  |  ← step-up first (A13)
|                      |  +-------------------------------------------+  |
|                      |  ! Awaiting confirmation:                   |  ← pending region (I5)
|                      |    alice.work@acme.example — old stays valid|     old identifier still active
|                      |   No account exists for that address...     |  ← non-enumerating copy (§5.3)
|                      |   Need help?  Contact your admin            |
+----------------------+-------------------------------------------------+
```

**Slots.** current identifiers filtered by `login_policy.enabled_identifier_types`, exactly-one-username; `IdentifierStore` (consumer-defined, design-level, N2) · step-up trigger (fresh-step-up carrier, F7) · add/change `Form` · **pending** region (new value awaiting confirmation, old still valid) · anti-enumeration copy · `LiveRegion`. **Verify-before-change completes before the write (outbox-audited, §6.3).**

**States (V2).** loading = submit busy. empty = n/a (an account always has at least one identifier). error = non-enumerating conflict copy + pending-state explanation (§5.3).

**Build deviations (`032ec`, built 2026-11-18).**

- **The anti-enumeration hedge is not rendered.** The drawing's *"No account exists for that
  address…"* pending-region line assumed a `200 + hedge` answer; `032ea` §8 Q5=A (2026-11-11)
  makes **both** branches leave with the byte-identical `303 ?pending=<type>` — the truth travels
  in the notification sent to whoever owns the address. `032ec` §14 **C6**.
- **`exactly-one-username enforced` is replaced by a two-row pending change.** A username change
  now behaves like an email change: the verified username stays valid through the pending window
  and the confirm promotes the new one (directory `000011` swaps the single unique index for two
  partial indexes, one per verified state). `032ec` §14 **C11** (user decision 2026-11-18,
  option C).
- **The confirmation code's destination is type-dependent.** An **email** change mails the code to
  the **new** address; a **username** or **phone** change mails it to the subject's **current
  email** (verified preferred, else the unverified registration identifier). A subject with no
  email sees only the email form; username/phone are read-only with *"Add an email address
  first."* `032ec` §14 **C12** (user decision 2026-11-18).
- **The registration identifier is not a pending change.** The `032ea` Q5 row (unverified but
  canonical) keeps its `pending` badge yet offers **no** code form and **no** "old stays valid"
  note — no code was ever issued for it and it has no predecessor. `032ec` §14 **C13**.
- **Current rows are filtered by `login_policy.enabled_identifier_types`**: a type the tenant
  disabled renders neither a current row nor a change form. `032ec` §14 **C14**.
- **The pending panel shows the pending value** and its copy reads *"We've sent a confirmation
  code. Enter it below to finish the change."* — the drawn *"old stays valid"* claim is false for
  a **first** identifier of a type. `032ec` §14 **C15**.
- **A rejected value lands inline.** A directory `FieldError` on the value is re-anchored onto the
  type's control so the summary links at a real anchor (`#<type>`), not a non-existent one.
  `032ec` §14 **C16**.

---

## B1–B4 cross-checks

| Check | B1 | B2 | B3 | B4 |
| --- | :-: | :-: | :-: | :-: |
| V1 wireframe drawn (boxed, named slots) | ✓ | ✓ | ✓ | ✓ |
| V2a loading + error state drawn | ✓ | ✓ | ✓ | ✓ |
| V2b empty state drawn *where reachable* (§5.2) | n/a | ✓ | n/a | n/a |
| V3 only `020b` §3 components or §9.2 amendments | ✓ | ✓ | ✓ | ✓ |
| V4 `§5.3` error taxonomy | n/a | ✓ | ✓ | ✓ |
| V5 A13 step-up trigger + return | n/a | n/a | **✓** | **✓** |
| V6 verify-before-change pending state | n/a | n/a | n/a | **✓** |
| V8 nav matches `019` §5.3; `aria-current` | ✓ | ✓ | ✓ | ✓ |
| V9 help slot fixed position | ✓ | ✓ | ✓ | ✓ |
| V10 tokens only, no custom CSS on security controls | ✓ | ✓ | ✓ | ✓ |

---

## 11. Approval record

| Round | Who | Verdict | Date |
| --- | --- | --- | --- |
| Self-grill + independent `design-critic` | agent | findings applied (parent `022` §8) | 2026-10-17 → 2026-10-20 |
| User review (Status → `APPROVED`) | **user** | **APPROVED** — decisions applied to md + HTML companions | 2026-10-20 |
