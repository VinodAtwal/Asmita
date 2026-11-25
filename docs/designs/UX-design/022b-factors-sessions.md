# 022b — Factors & sessions wireframes (UX.3, pages B5–B9)

> **Status**: `APPROVED` (user approved 2026-10-20). Wireframes drawn (B5–B9); grilled (r1–r10, §8 of parent).
> **Parent**: [`022-auth-self-service-wireframes.md`](022-auth-self-service-wireframes.md) — read
> §3–§7 first (the account-center model, render contract, state triad, step-up, confirmations and
> standards all live there).
> **Pages**: B5, B6, B7, B8, B9 · **Feeds**: `M2.3` (B5), `M2.4` (B6/B7), `M2.2` (B8),
> `M2.1`/`M2.2` (B9 grants), `D017`/`M3.2` (step-up policy).
> **Research**: `R` §5 (credential/method hub, backup codes), §6 (sessions), §7 (connected apps).

All wireframes are drawn **inside the account shell** (`020c` §3.3) and use **tokens only** for
text/controls, with tenant branding scoped so it never restyles a security control (constraint 5).

---

## 0. Why we're building this

### Problem statement

The credential-method hub (B5 passkeys, B6 authenticator app, B7 backup codes), sessions (B8) and
connected apps (B9) have no wireframe. These are the pages where a user *manages their security
posture* after enrolment — adding/removing factors, terminating sessions, revoking grants — and they
carry the sharpest edge cases: removing the last factor (lock-out), regenerating backup codes
(invalidating the old set), revoking the current session (self sign-out). Without a design, the
list-of-methods shape, the lock-out acknowledgement and the "signed out" row state are improvised.

### Value

Fixing the method/session/grant management interaction once — a **list-of-methods with per-row status
and add/replace/remove**, a **sessions table with the current session marked + revoke-all-others**, and
a **connected-apps list with grouped scope wording + Revoke access** — lets `M2.2`/`M2.3`/`M2.4`
(reusing the `021` A8/A9/A10 enrolment components) build against a reviewed contract and bakes in the
lock-out guard and the "revoking current session signs you out" rule that are easy to get wrong.

### Criticality & priority

*Product*, part of `UX.3`, **now** — the design gate for the account-center security surfaces feeding
the `M2` proof gate. Blast radius if wrong: a user who removes their last factor locks themselves out,
a regenerated backup set that leaves old codes valid is a **security defect**, and revoking the current
session with no explanation strands the user. **Task id + Depends → Done when:** `UX.3` · `UX.0`,
`UX.1` → *wireframes approved; feeds 2.5*. Design-only; parallel-safe with `UX.2`/`UX.4`/`UX.5`.

---

## B5 — Passkeys (list / add / remove)

`GET/POST /t/{tenant}/account/passkeys` · owner `M2.3` · `019` §5.1 B5

**Purpose.** List-of-methods for passkeys: name + source label + created/last-used, "Create a passkey"
(reusing the `021` A8 enrolment component), **rename** (v1, Q10) and remove per row, a **lock-out guard** when removing
the last factor (research §5). **Add and remove are behind step-up** (adding an authenticator credential is a
security-relevant mutation, §6.1); remove additionally requires confirmation (`a-confirm-dialog`, §6.1/§6.2). The **passkey maximum** is a per-tenant config key (`D017`), **default 10, fail-closed to the default when unset** (Q4); reaching the cap disables `Create a passkey` with an explanation. **No Microsoft-style restricted-recovery state in v1** — warn instead.

**Slots.** `Title` "Passkeys" · `Factors` rows (a-card/a-table: label, source, created, last used) ·
"Create a passkey" CTA (**step-up** + fresh-step-up carrier before A8 enrolment; **disabled at the configurable cap** with an explanation) · per-row rename/remove · step-up trigger (fresh-step-up carrier, F7) · `a-confirm-dialog` for remove · lock-out guard
when the removed key is the last factor · soft prompt to add a second key (Q4). Submit button disabled during submit (value-bearing inputs stay enabled/serialize, F19); `LiveRegion` announces progress.

**Wireframe**

```
+------------------------------------------------------------------------+
| ◧ Acme IAM                                    alice ▾      Sign out     |
+----------------------+-------------------------------------------------+
| Overview             |  Passkeys                                        |  ← <h1>
| Profile              |  ─────────────────────────────────────────────   |
| Password             |  +-- Your passkeys (a-table) -----------------+  |
| Identifiers          |  | Label        Source   Created   Last used   |  |
| Passkeys      (here) |  | MacBook Pro  iCloud   2026-08   2 min ago   |  |
| Authenticator app    |  |             [ Rename ] [ Remove ]           |  |
| Backup codes         |  | YubiKey 5C   USB      2026-09   3 days ago  |  |
| Sessions             |  |             [ Rename ] [ Remove ]           |  |
| Connected apps       |  +-------------------------------------------+  |
|                      |  [=== Create a passkey ===]                      |
|                      |  ─────────────────────────────────────────       |
|                      |  ! Removing your last passkey could lock you    |  ← lock-out guard
|                      |    out. Add another method first. ([Add TOTP])  |
|                      |  ! Limit reached (10 of 10). Remove one to add  |  ← cap guard (configurable)
|                      |    another.                                     |
|                      |   Need help?  Contact your admin                 |
+----------------------+-------------------------------------------------+
   (Create → A13 step-up, then a-confirm modal is only for Remove: "Remove 'MacBook Pro'? Cancel is default focus")
```

**Slots.** `Factors` rows (`a-table`: label, source, created, last used) · `Create a passkey` CTA (reuses `021` A8; **step-up** + fresh-step-up carrier before enrolment; **disabled at the configurable cap** with an explanation) · per-row `Rename` (no step-up, v1) / `Remove` (`a-confirm-dialog` + step-up + fresh-step-up carrier) · lock-out guard when removing the last factor · soft prompt to add a second key (Q4) · `LiveRegion`.

**States (V2).** loading = list `a-skeleton`. empty = `a-empty-state` "No passkeys yet" + "Create a passkey". error = non-hybrid/browser error handled per `021` A8 fallback; remove failure restores row.

**Build deviations (`032ec`, built 2026-11-18).**

- **The lock-out guard renders only when a passkey exists.** The drawing gates it on "removing the
  last factor", which also matched a page with **zero** passkeys — where the copy *"Removing your
  last passkey could lock you out"* is meaningless. The strip now requires `count > 0`
  (`032ec` §14 **C18**, found by the live walk; the Remove button still stays enabled when one
  method remains, E22/A).
- **Rename ships as drawn** (Q10/E21/A): the `label` column lands in authn migration `000013`, the
  row's `Rename` opens an inline form (no step-up — a label-only write), and the input carries
  `maxlength=64` (`020b` **amendment A8**) so an over-long name is blocked before the round trip
  while the server still rejects it with a field error.
- **The passkey cap is the `D017` key** (`authn.webauthn.credential_max`, default 10, fail-closed);
  the cap guard disables `Create a passkey` exactly as drawn.

---

## B6 — Authenticator app (TOTP setup / replace)

`GET/POST /t/{tenant}/account/authenticator` · owner `M2.4` · `019` §5.1 B6

**Purpose.** Status card for TOTP (enabled-since) + setup wizard (QR + manual key + verify, reusing the
`021` A9 enrolment component); remove requires **step-up** + confirmation (research §5).

**Slots.** `Title` "Authenticator app" · status card (`a-panel`: on/off, enabled-since) · setup wizard
(`a-qr` + manual key fallback + verify) · remove (behind step-up + confirmation, `a-confirm-dialog`) · step-up trigger (fresh-step-up carrier, F7) · re-enrol. `LiveRegion` for swaps.

**Wireframe**

```
+------------------------------------------------------------------------+
| ◧ Acme IAM                                    alice ▾      Sign out     |
+----------------------+-------------------------------------------------+
| Overview             |  Authenticator app                               |  ← <h1>
| Profile              |  ─────────────────────────────────────────────   |
| Password             |  +-- Status ---------------------------------+  |
| Identifiers          |  | Authenticator app   ● on   since 2026-08-12 |  |
| Passkeys             |  |             [ Replace ]  [ Remove ]         |  |
| Authenticator (here) |  +-------------------------------------------+  |
| Backup codes         |  +-- Set up (shown when off/replacing) ------+  |
| Sessions             |  | 1. Scan this QR  [▩▩▩▩]                     |  |
| Connected apps       |  |    or enter key manually:                   |  |
|                      |  |    JBSW Y3DP EHPK 3PXP  (copy)              |  |
|  ! Danger zone       |  | 2. Enter the 6-digit code                   |  |
|                      |  |    [ 123456 ]   [=== Verify ===]            |  |
|                      |  +-------------------------------------------+  |
|                      |   Need help?  Contact your admin                 |
+----------------------+-------------------------------------------------+
   (Remove opens a-confirm-dialog; lock-out guard if last factor)
```

**Slots.** status card (`a-panel`: on/off, enabled-since) · setup wizard (`a-qr` + manual key + verify, reuses `021` A9) · `Remove` (step-up + `a-confirm-dialog` + fresh-step-up carrier) · re-enrol · lock-out guard · after success, guide to B7 · `LiveRegion`.

**States (V2).** loading = wizard/status `a-skeleton`. empty = not configured → setup wizard CTA. error = verify-category hint per `021` A9; remove failure restores the card. No PII in notices.

> **`033` build note (B6, built 2026-11-09).** Shipped as drawn, with these resolutions:
> - **Status card** reads `on` / `off` plus ` · since 2 Jan 2006` (`authn.totp_secrets.verified_at`)
>   — the enabled-since date, never the secret.
> - **Step-up** gates **Remove only** (F7's fresh-step-up carrier): setup, replace and first
>   generate run without it, exactly as `033` D16 records; Remove = `DefaultStepUpChecker`
>   (5 min) → `a-confirm-dialog` → `POST /reauth` → `DeleteTOTP`, audited
>   `authn.mfa.removed {"method":"totp"}`.
> - **Lock-out guard** is deny-closed: policy `Required` + verified TOTP + **no active backup
>   codes** ⇒ Remove is refused with a page alert and a link to B7 — replace stays available, so
>   nobody is trapped. The refused copy is the fixed `"Generate backup codes first."`.
> - **Progressive nav:** the sidebar lists only shipped routes (`033` D11) —
>   Overview · Authenticator app · Backup codes — so Profile/Password/Identifiers/Passkeys/Sessions/
>   Connected apps/Danger zone appear when `032e`/`M5.1` land, never as dead links.

---

## B7 — Backup codes (view / regenerate)

`GET/POST /t/{tenant}/account/backup-codes` · owner `M2.4` · `019` §5.1 B7

**Purpose.** View/regenerate the recovery backup-code set: **single-show codes** — count from the
tenant's `mfa.backup_codes.count` policy, registry default **10** (`033` §8 Q4-A supersedes the
earlier "16"; GitHub-style `dddd-dddd` format) — with download/copy;
**regeneration requires step-up** and **invalidates the old set**; offer to terminate other sessions
(research §5; inherited from `021` A10). Codes are **single-show/display-once** (F11) — no persistent remaining count across views.

**Slots.** `Title` "Backup codes" · status (generated, not yet viewed/saved acknowledgement) · `Generate` CTA (first-time generation — **no step-up**, nothing to invalidate) / `Regenerate` CTA (behind step-up + confirmation, `a-confirm-dialog`, invalidates the old set) · step-up trigger (fresh-step-up carrier, F7) · single-show code display (`a-secret`/`a-code`, copy + download) · acknowledgement to confirm saved · warning that codes are recovery-only, never the sole factor. `LiveRegion` announces generation/regeneration.

**Wireframe**

```
+------------------------------------------------------------------------+
| ◧ Acme IAM                                    alice ▾      Sign out     |
+----------------------+-------------------------------------------------+
| Overview             |  Backup codes                                    |  ← <h1>
| Profile              |  ─────────────────────────────────────────────   |
| Password             |  +-- Status ---------------------------------+  |
| Identifiers          |  | Backup codes   ● generated   saved: yes     |  |
| Passkeys             |  | Recovery only — never your only factor.     |  |  ← warning
| Authenticator app    |  +-------------------------------------------+  |
| Backup codes  (here) |  [=== Regenerate codes ===]                      |  ← step-up + dialog
| Sessions             |  ─────────────────────────────────────────────   |
| Connected apps       |  +-- Your new codes (shown once) ------------+  |  ← single-show
|                      |  |  4F2A-9K7L   8M3Q-1XZP   6TWD-0RVE          |  |
|  ! Danger zone       |  |  2N8H-5CJ4   1B7Y-3QMG   9LKF-2WDS          |  |
|                      |  |  7P4T-6XHN   3R9C-8VJA   5Z2B-4KTF          |  |
|                      |  |  0QWM-7EDH   6HNR-2PVA   4XTZ-9LME          |  |
|                      |  |  1KDR-8WQS   7YBC-3NFG   5UPJ-0VXA          |  |
|                      |  |  2MWT-6KDE   9RHQ-4SZN                       |  |
|                      |  |  [ Copy ]  [ Download ]                      |  |
|                      |  |  [x] I have saved these codes  [ Done ]     |  |  ← ack required
|                      |  +-------------------------------------------+  |
|                      |   Need help?  Contact your admin                 |
+----------------------+-------------------------------------------------+
```

**Slots.** status (generated + saved ack) · `Generate` CTA (first-time, no step-up) / `Regenerate` CTA (step-up + `a-confirm-dialog`, invalidates the old set) · single-show display (`a-secret`/`a-code`, copy + download) · acknowledgement before dismiss · recovery-only warning · `LiveRegion`. **No persistent remaining-count across views (F11).**

**States (V2).** loading = busy. empty = no codes generated → "Generate backup codes". error = non-hybrid; regenerate failure restores prior state. Backup codes display-once (revealed once on generation). No PII in notices.

> **`033` build note (B7, built 2026-11-09).** Shipped as drawn, with these resolutions:
> - **Code count = policy, not the wireframe's 16** (`033` §8 Q4-A, 2026-11-05). The rendered
>   count is the tenant's `mfa.backup_codes.count` value — the registry default is **10** — so the
>   server policy stays the single authority. The "16" above is superseded; a tenant that wants 16
>   sets the key. Nothing else about the grid changes.
> - **`saved` is persisted** (`033` §8 Q5-A): `POST … action=done` requires `ack=on` as
>   server-side authority and writes `backup_codes.acknowledged_at` (migration `000011`), so the
>   status line `"generated · saved: yes|no"` is honest across views. Regenerating replaces the
>   set and resets the flag to NULL by construction (DELETE+INSERT). The ack writes **no** audit
>   row — presentation state, not a security mutation.
> - **Generate and Regenerate render the grid directly** (POST→200, display-once F11) — a PRG
>   would lose the only showing. Generate has **no** step-up; Regenerate does (`backup_codes_regen`).
> - **"Terminate other sessions" is not rendered** — that slot is B8 (`032e`); `033` ships no
>   session list. The recovery-only warning and the `LiveRegion` are present.

---

## B8 — Sessions (list / revoke / revoke-all)

`GET/POST /t/{tenant}/account/sessions` · owner `M2.2` · `019` §5.1 B8

**Purpose.** Table of active sessions with **current session marked**, per-row revoke, and a **revoke-all-other-sessions** bulk action.
Revoking the current session signs the user out; a **"signed out" row state** is the graceful
post-revoke treatment (research §6). Session display: **device + approximate location + last-active by default** (location is IP-derived, shown only to the authenticated user on their own sessions, **on by default**, tenant policy can disable — Q5, overrides F12); location is classified PII (STRUCTURE rule 7).

**Slots.** `Title` "Sessions" · `Sessions` (`a-table` of `a-session-row`: device, approximate location, last active, current
marker) · per-row Revoke (confirmation for revoke-all-others or explicit revoke; revoke current → sign-out confirmation) · "Revoke all other sessions" (hidden until another session exists; **step-up in the v1 default set**, §6.1) · current-session revoke → sign-out confirmation. `LiveRegion` for HTMX updates.

**Wireframe**

```
+------------------------------------------------------------------------+
| ◧ Acme IAM                                    alice ▾      Sign out     |
+----------------------+-------------------------------------------------+
| Overview             |  Sessions                                        |  ← <h1>
| Profile              |  ─────────────────────────────────────────────   |
| Password             |  +-- Active sessions (a-table) ---------------+  |
| Identifiers          |  | Device       Location   Last seen Action    |  |
| Passkeys             |  | This device ● Berlin, DE now       [ Sign out ] |
| Authenticator app    |  | Chrome/Win   London, GB 2 hrs ago  [ Revoke ]  |
| Backup codes         |  | Firefox/macOS Lyon, FR  3 days ago [ Revoke ]  |
| Sessions      (here) |  +-------------------------------------------+  |
| Connected apps       |  [=== Revoke all other sessions ===]             |  ← step-up (v1) + dialog
|                      |  ─────────────────────────────────────────────   |
|  ! Danger zone       |  Revoking this device signs you out immediately. |  ← self sign-out note
|                      |   Location is approximate (from IP).          |  ← PII/source note, Q5
|                      |   Need help?  Contact your admin                 |
+----------------------+-------------------------------------------------+
   (This-device row → sign-out confirmation "Sign out from this device?")
```

**Slots.** `Sessions` (`a-table` of `a-session-row`: device, approximate location, last active, current marker) · per-row `Revoke` (**single other session → confirmation only, no step-up in v1; current session → sign-out confirmation**, NEW-3) · `Revoke all other sessions` (step-up + `a-confirm-dialog`; hidden until another session exists) · signed-out row state · **device + approximate location + last-active by default; location on by default for the user's own sessions, tenant policy can disable (Q5, overrides F12)** · `LiveRegion`.

**States (V2).** loading = table `a-skeleton`. empty = only current session → revoke per-row doubles as sign-out; bulk action hidden. error = revoke failure restores row + `a-alert`. No PII in notices.

> **`032ed` build note (S4d, 2026-11-19) — not a deviation.** B8 is built at
> `GET/POST /t/{tenant}/account/sessions` (`032ed` §6): the `a-table` with the `This device ●` current
> marker, per-row `Revoke` (other session → confirmation; current session → the sign-out
> confirmation), `[ Revoke all other sessions ]` behind `ActionSessionsRevokeAll` step-up +
> `a-confirm-dialog` (hidden until a second session exists), the signed-out row state and both footer
> notes. The *"tenant policy can disable"* location slot is satisfied by the **existing**
> `authn.session.location.enabled` key (default `true`, registered at `token/policy.go:44`/`:177`,
> read in `session.Store.List` — inherited from `023a`/`023` §8 Q4; B8 only renders a `nil` location
> as `Unknown`), so **nothing was deferred** and this is a build note, not a deviation — `032ed`
> §15 C6's original "key deferred" premise is retracted (§18 Q4 = A). Tests: `032ed` I1–I10/I14.

---

## B9 — Connected / authorized apps (OIDC grants)

`GET/POST /t/{tenant}/account/apps` · owner `M2.1`/`M2.2` · `019` §5.1 B9

**Purpose.** List of authorised apps (name, **grouped plain-language scopes**, authorised date,
last used) with **Revoke access** (RFC 7009 token revocation under the `016` grant, `R` §7). Group/
explain scopes using **`a-consent-scopes`** (F9), state the consequence of revoking; last-used depends on the build dependency (Q6). Scope wording from the plain-language scope catalogue owned by `authn` (consistent with `021` Q8). Revoke access behind confirmation (`a-confirm-dialog`) + **step-up in the v1 default set** (§6.1).

**Slots.** `Title` "Connected apps" · `Grants` (`a-table`/`a-card`: app name, grouped scope summary via `a-consent-scopes`, authorised, last used) · per-row "Revoke access" (confirmation, `a-confirm-dialog`, §6.2) · scope wording from the plain-language catalogue (Q6). `LiveRegion` for HTMX updates.

**Wireframe**

```
+------------------------------------------------------------------------+
| ◧ Acme IAM                                    alice ▾      Sign out     |
+----------------------+-------------------------------------------------+
| Overview             |  Connected apps                                  |  ← <h1>
| Profile              |  ─────────────────────────────────────────────   |
| Password             |  +-- Authorized apps (a-table) ---------------+  |
| Identifiers          |  | App          Access              Authorized |  |
| Passkeys             |  | Calendar     Read your profile   2026-09-01 |  |
| Authenticator app    |  |              [a-consent-scopes: "See your   |  |
| Backup codes         |  |               name & email"]    [ Revoke ]  |  |
| Sessions             |  | Notes app    Sign you in, offline 2026-08-15|  |
| Connected apps (here)|  |              [..]               [ Revoke ]  |  |
|                      |  +-------------------------------------------+  |
|  ! Danger zone       |   No apps have access ... (empty state alt)      |  ← a-empty-state
|                      |   Need help?  Contact your admin                 |
+----------------------+-------------------------------------------------+
   (Revoke → a-confirm-dialog; step-up in v1 default set; last-used when available, Q6)
```

**Slots.** `Grants` (`a-table`: app name, grouped plain-language scopes via **`a-consent-scopes`** F9, authorised, last-used) · per-row `Revoke access` (`a-confirm-dialog` + step-up, §6.1/§6.2) · scope wording from `authn` plain-language catalogue (`021` Q8) · `LiveRegion`.

**States (V2).** loading = list `a-skeleton`. empty = `a-empty-state` "No apps have access to your account". error = revoke failure restores the row + `a-alert`. No PII in notices.

---

## B5–B9 cross-checks

| Check | B5 | B6 | B7 | B8 | B9 |
| --- | :-: | :-: | :-: | :-: | :-: |
| V1 wireframe drawn (boxed, named slots) | ✓ | ✓ | ✓ | ✓ | ✓ |
| V2a loading + error state drawn | ✓ | ✓ | ✓ | ✓ | ✓ |
| V2b empty state drawn *where reachable* (§5.2) | ✓ | ✓ | ✓ | ✓ | ✓ |
| V3 only `020b` §3 components or §9.2 amendments (`a-confirm-dialog`) | ✓ | ✓ | ✓ | ✓ | ✓ |
| V4 `§5.3` error taxonomy | ✓ | ✓ | ✓ | ✓ | ✓ |
| V5 A13 step-up trigger + return | **✓** (add + remove) | **✓** (remove) | **✓** (regenerate) | **✓** (revoke-all) | **✓** (revoke) |
| Lock-out / self-sign-out guard | **✓ (last key)** | **✓ (last factor)** | n/a | **✓ (current session)** | n/a |
| V8 nav matches `019` §5.3; `aria-current` | ✓ | ✓ | ✓ | ✓ | ✓ |
| V9 help slot fixed position | ✓ | ✓ | ✓ | ✓ | ✓ |
| Reuses `021` A8/A9/A10 components (no re-draw) | ✓ | ✓ | ✓ | n/a | n/a |
| V10 tokens only, no custom CSS on security controls | ✓ | ✓ | ✓ | ✓ | ✓ |

---

## 11. Approval record

| Round | Who | Verdict | Date |
| --- | --- | --- | --- |
| Self-grill + independent `design-critic` | agent | findings applied (parent `022` §8) | 2026-10-17 → 2026-10-20 |
| User review (Status → `APPROVED`) | **user** | **APPROVED** — decisions applied to md + HTML companions | 2026-10-20 |
