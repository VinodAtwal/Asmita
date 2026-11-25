# 032ed — The account centre, session & lifecycle surfaces: B8–B10, A13–A16

> **Status**: `APPROVED` — **user, 2026-11-12**. Both grill rounds are recorded (self-grill +
> independent `design-critic`), and every open question in this set is answered.
> **Parent**: [`032e-registration-selfservice.md`](032e-registration-selfservice.md) (shared
> decisions **D-E1…D-E11** bind here) · **Slice**: S4 · **Part**: 3 (`M2`)
> **Research**: [`2026-11-10-technical-registration-selfservice.md`](../../research/2026-11-10-technical-registration-selfservice.md)
> axis 4 (F4.1–F4.4, R4.1–R4.4).
> **Wireframes**: [`022b-factors-sessions.md`](../UX-design/022b-factors-sessions.md) §B8, §B9 ·
> [`022c-danger-zone.md`](../UX-design/022c-danger-zone.md) §B10 ·
> [`021c-recovery-lifecycle.md`](../UX-design/021c-recovery-lifecycle.md) §A13, §A14, §A15, §A16.
> **Depends**: **`032ec`** (its nav list; `UserWriter.Deactivate` if the split is re-merged) ·
> `023` (`SessionReader`/`SessionWriter`/`GlobalRevoker`, RP-initiated logout) · `033`
> (account shell, `SessionResolver`, `DefaultStepUpChecker`, the A14-lite this-device path) ·
> `032c` (the `/error` document, the no-`next=` rule).
> **Ships no migration.** — every store this doc writes already exists.

## 0. Why we're building this

### Problem statement

`033` shipped A14 as a **two-action lite** and wrote, in its own handover, exactly what was left:
*"the session-count summary (`a-session-row`, needs the M2.2 session list), `[ Sign out of other
sessions ]`, `[ Sign out everywhere ]` with its latency honesty, and the RP-initiated interstitial
(`033` §7.2 L2)"* stay `M2.5`/`032e` (`033` §5.5 build note). So today a user who suspects
compromise **cannot sign out everywhere** — the single most important recovery affordance in a
session-management UI is missing, and `022b` §B8/§B9's whole purpose ("sign out a stolen
session", "cut off a third-party app") is unreachable: `SessionReader.ListSessions`/`ListGrants`
and `SessionWriter.Revoke`/`RevokeAllOthers`/`RevokeGrant` have been sitting unused behind
`contract/session.go:45-55` since M2.2. The account nav ends at "Backup codes"
(`account.go:59-65`), so **Sessions and Connected apps do not exist as pages at all**, and the
Danger zone — which `022c` says must render *last* with `a-alert variant=warning` — is absent
while `UserWriter` has no lifecycle write to drive it. Behind the scenes, `A15`'s `/error`
document still renders the raw error code as its headline (`flows/templates/error.html`: `<h1>Error</h1>
<p>{{.Error}}</p>`) — the exact thing `021c` §A15 forbids (*"human headline; NEVER the error code"*)
— with no attributable/unattributable modes and no client name; and `A16`'s session-expired
interstitial does not exist, so an expired session lands on a bare code instead of a resume.

### Value

This completes `019` §5.1's account family (B8/B9/B10) and `021c`'s lifecycle family (A13's
remaining names, full A14, A15, A16), retires the `033` §1.2 handover, and makes the M2.2 session
machinery — the largest body of shipped-but-unconsumed code in the repo — actually reachable by a
user. It closes `spec.md` §5.1's `B-sessions`/`B-apps` rows, delivers the **compromise-response**
path the Part 3 proof gate depends on, and gives A13's remaining moments their names so step-up
never says a bare "Confirm it's you" (`021c` Q12).

### Criticality & priority

Blast radius if wrong: a **B8 revoke that does not revoke** (or revokes the wrong subject) leaves
a stolen session alive while the user believes they are safe — the worst possible failure mode for
this page; a **B10 Deactivate that does not end sessions** keeps a disabled account working for
its access-token TTL (index O3); an **A14 "everywhere" that is really "here"** is a security
lie the user will act on; and an **A15 that reflects `error_description` into a headline** leaks
internals to end users (RFC 6749 §4.1.2.1 says it is for the *client developer*). **Priority:
this is the last of the five `032e` docs** — it consumes `032ec`'s nav list, ships no migration,
and is otherwise independent of `032eb`.

**Task id + Depends → Done when** (restated from `MILESTONES.md`):
> **`M2.5`** · *Depends* `UX.6`, `1.3`, `2.2` → *Done when* **"flows collect profile attributes per
> schema; validation rejections are server-side and safe."**

That sentence is `032ea`'s + `032ec`'s B2; this doc closes the *rest* of the `033` §1.2 handover
(B8–B10, A13–A16) so M2.5 can be judged against its own `Done when` **and** the Part 3 proof
gate's account surface. M2.7 (audit events) then audits the real events rather than `501` stubs,
per the user's reopen order.

---

## 1. Scope

**In**: B8 sessions (list / per-row revoke / revoke-all-other / this-device sign-out), B9 connected
apps (list + revoke access), B10 **Deactivate** only, A13's remaining `stepUpTitles` rows (plus one
new action constant), full A14 (three escalating actions + session-count summary), A15's two
modes, A16's expired interstitial, the final nav order (`Sessions`, `Connected apps`, `Danger zone`
last), `directory/contract.UserWriter.Deactivate`.

**Out** (owned elsewhere): B10 **Delete** + `restore_until` + grace + purge — **user decision
`032e` §8 Q4, 2026-11-11** (moved to M1.2 + D017); `SelfServiceLifecycle` is design-level only (`022c` N2);
admin re-enable → M5.1; `025b`'s error taxonomy port onto `error.html` → M5.1 (carried in the
`032c` §13 list); B1–B5 → `032ec`; A11/A12 → `032eb`; the `025b` audit-viewer wiring → M5.1.

**Priority & scope check**: product, required by the Part 3 proof gate's compromise-response path
and by the `033` handover ⇒ **now**. The one genuinely infra-adjacent item — the RP-initiated
interstitial — is **surfaced as §18 Q1 rather than built silently**, because doing it safely means
either reusing the engine's post-logout allow-list check or duplicating it (an open-redirect
surface). **No new Go dependencies. No migration.** *Decided:* the RP-initiated interstitial is
**deferred by the user (§18 Q1 A, 2026-11-11)** — it is now a named carry-forward in the index
*Out of scope* table rather than an open fork.

---

## 2. Decisions

### E25 — B8's approximate location: on by default, and is there a policy key?

**The premise of this option set was wrong and is corrected (§18 Q4, 2026-11-11).** There is
nothing to register and nothing to defer: the key `authn.session.location.enabled` has existed
since M2.2 — `token/policy.go:44` (constant) and `:177` (`Default: true, Decode: decodeBool,
Validate: validateBool`) — and `023-sessions-and-tokens.md:200` already names it the authority for
*"tenant policy can disable location display"* (`023` §8 **Q4**, answered by the user in M2.2).
It is consumed in the read model, not at the render site: `session/store.go:604`
(`locEn := s.bool(ctx, keyLocationEn, true)`) and `:646` (`if locEn && country != nil …`), which
is `023a:501`'s spec verbatim — *"`List` … returns `Location=nil` when
`authn.session.location.enabled=false`"* — and it is integration-tested at
`store_integration_test.go:302-315`. The store resolves it through `New`'s `cfg`
(`authn.go:120` passes `nil` ⇒ `effectiveFromContext`, `store.go:69-73`), so the request-scoped
`Effective` from G1's resolution middleware is what reaches `ListSessions`.

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ **user-confirmed 2026-11-11 (§18 Q4, after correction)** | **Render `SessionSummary.Location` when non-nil with the fixed source note *"Location is approximate (from IP)."*; inherit the existing `authn.session.location.enabled` key — register nothing, defer nothing** | The control is free **and already wired end to end**: `contract.SessionSummary.Location *Location` (`contract/session.go:28`, *`nil when disabled/unavailable ⇒ render "Unknown"`*) is filled by `ListSessions`, which already reads the key (`store.go:604`/`:646`) and already has the test (`store_integration_test.go:302-315`). B8 therefore satisfies `022b` §B8 Q5's *"tenant policy can disable"* **without a line of new code** — the render's job is only the half `U2` covers: `nil ⇒ "Unknown"`, never an empty cell. The draft's stated reason for A (*"a key with one consumer… register it later, one line at the render site"*) is **struck** — there is nothing to register and the gate belongs in the read model, not the render. |
| B | Register `authn.sessions.show_location` (default `true`) now | **Rejected — duplicate authority.** `023-sessions-and-tokens.md:200` already owns this concept under `authn.session.location.enabled`, with `023a:501`/`023a:602` as its spec and `store.go:604` as its implementation. Two keys for one setting is exactly the duplicate-authority defect the *one owner per thing* rule prevents, and a tenant setting one while the other stayed `true` would have had undefined behaviour. *(This was the option first picked at §18 Q4 before the evidence above was found; the user then chose A on the corrected record.)* |
| C | Omit location entirely | Contradicts the wireframe's explicit *device + approximate location + last-active by default* and throws away `023a`'s location capture for no gain. |

### E26 — B8's "Revoke all other sessions" needs a step-up; there is no action constant for it

`DefaultStepUpChecker`'s switch (`stepup.go:59-60`) and `stepUpTitles` know ten actions; **none
of them is "revoke all sessions"** — `ActionConnectedAppsRevoke` is B9's.

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **Add `ActionSessionsRevokeAll = "sessions_revoke_all"`** to the constants, to `DefaultStepUpChecker`'s switch, and to `stepUpTitles` (*"before signing out your other sessions"*) | `022b` §B8 V5 mandates step-up for revoke-all and its slot says *"'Revoke all other sessions' (hidden until another session exists; **step-up in the v1 default set**)"*. Reusing `ActionConnectedAppsRevoke` would name the wrong action in the modal header — `021c` Q12 exists precisely so the header names what is authorised. |
| B | Reuse `ActionAccountDeactivate` | The modal would read *"…before deactivating your account"* for a session action — the failure `021c` Q12 forbids. |
| C | No step-up on revoke-all | `022b` V5 requires it, and bulk-sign-out is the highest-blast action on the page. |

Note: an **unknown** action already returns `needsStepUp=true` (deny-closed default branch), so
option A is about correct *copy*, not about gating — but a bare title means `readStepUp` renders
**no modal** (`stepup.go:94`: `stepUpTitles[action] == ""` ⇒ empty state), which would silently
drop the gate. Both the constant **and** the title row are required.

### E27 — B9's plain-language scope wording

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **Reuse `scopeRows` / `scopeCopy` from `consent.go` as-is** | The catalogue already exists and is already *"owned by `authn`"* exactly as `022b` §B9 requires (`consent.go:14-21`: four protocol constants, *"no registry, no config, no i18n seam"*), and `scopeRows` (`:190-198`) already keeps unknown scopes visible with an empty description rather than dropping them. B9's revoke rows and the consent page then say the **same words** about the same scope — the consistency `022b` §B9 asks for, for free. |
| B | A second catalogue for B9 | Guarantees the two surfaces disagree about `offline_access` — the exact inconsistency §B9 warns against. |
| C | Raw scope names (`offline_access`) | Developer vocabulary in a consumer-facing table; `022b` §B9's whole point is plain language. |

`scopeRows` moves to a shared file (`scopes.go`) so both callers import the same symbol; no
behaviour change.

### E28 — B10: Deactivate only, and what happens afterwards (**`032e` §8 Q4, 2026-11-11**)

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ **user-confirmed 2026-11-11 (§18 Q2 = A)** | **Ship the Deactivate card only. No self-restore, no Delete card, no pending state.** | `032e` Q4's recorded answer: *"Deactivate only; Delete/grace/`restore_until`/purge deferred → `spec.md` §5.1 `B-danger` stays unmet."* The `022c` prerequisites (`M1.2` deletion state + `restore_until`, `D017` grace key, purge job) all belong to other milestones and building a half of them here would fabricate columns the wireframe forbids inventing. The zone still renders `a-alert variant=warning` + the intro, so the *visual separation* `022c` mandates is intact. |
| B | Also build a **self-restore** interstitial on the sign-in path (`022c` N7) | A user who deactivates cannot sign in, so "You can re-enable later" is only true if *someone* can re-enable. An admin can (M5.1). A self-restore needs an authentication path for a disabled account — which is precisely what Deactivate removes — so it is a genuine design problem, not a rendering one. Deferred with the rest of `022c`'s lifecycle, surfaced as §18 **Q2**. |
| C | Ship Delete with a fabricated grace period | Invents `restore_until`/status columns and a purge job that `022c` explicitly records as *prerequisites owned by `M1.2`/`G1`*. Rejected. |

**Deviation recorded (§15 C1):** `022c` §B10 draws **two** cards; v1 renders **one**. The intro
copy is adjusted to drop *"delete starts a grace period you can cancel"* so nothing on screen
promises a feature that does not exist.

### E29 — A14's shape: three actions, and the RP-initiated interstitial

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ **user-confirmed 2026-11-11 (§18 Q1 = A, deferred)** | **Build the three escalating actions + session-count summary now; surface the RP-initiated interstitial as §18 Q1 (not built here)** | `033` handed over all four, but they are not the same risk class. The three actions are pure `flows` work over seams that already exist (`SessionReader.ListSessions`, `RevokeAllOthers`, `GlobalRevoker.RevokeAllForSubject`, `Sessions.EndSession`). The interstitial means **`flows` handling `/end_session`**, which the engine (`d.Provider`) owns today and which validates the post-logout target against the client's registered allow-list in `opstorage/logout.go:143`. Re-implementing that in `flows` duplicates an open-redirect control; *not* reimplementing it means reading `post_logout_uris` through a new seam. That is a real fork with a security consequence — the user should choose, not me. |
| B | Build all four now, with a new `PostLogoutTarget(ctx, clientID, uri) (string, bool)` seam over `opstorage`'s existing check | Delivers `033` L2 in full. Cost: two implementations of the same allow-list rule (a critic-flagged duplication), plus a new seam and a new failure mode at logout — for a path whose only current gap is that the cookie is swept one request later. |
| C | Three actions only, silently dropping the interstitial | `033` handed it over explicitly; dropping it without a decision violates the no-silent-deferral rule. |

### E30 — A15's "Return to …" button vs `032c` §8 Q7 #4

`032c` recorded that `/error` renders **never with an exit link**: *"an engine-side error has no
safe place to return to, and any authRequestID in the query is untrusted here."* `021c` §A15
draws one.

| # | Option | Reasoning |
| --- | --- | --- |
| **A′** ✅ **user-confirmed 2026-11-11 (§18 Q3)** — A plus one tightening | **Attributable mode resolves the client from a *stored, live* `auth_requests` row and links only to a `redirect_uri` that is on that client's registered list — never to a query value; the href carries `error` (a known code) and `state` (the stored row's) and **never `error_description`** | This satisfies both documents: `032c`'s stated objection was that a **query** `authRequestID` is untrusted; here the id is loaded, checked live, and the destination is an exact member of `authn.clients.redirect_uris` (validated `opstorage`-side, `000001:16`). The wireframe's *"Return to Acme Analytics"* slot renders. `032c` §8 Q7 #4 is **reopened narrowly and recorded** (§15 C2) — it stays fully in force for every other error path. **Tightening added at review:** the draft's `error_description=<desc>` was the only query-controlled string that would leave our origin for a third party, so it is dropped; `state` replaces it because an RP that receives an error without `state` cannot correlate it (`zitadel/oidc` sends both — `AuthResponseURL`). |
| B | Keep `032c`'s no-exit rule: attributable mode shows the client name + collapsed `<details>` + the existing live-aware *"Back to sign in"* | Zero reopened decisions; the *"Return to …"* slot stays unrendered and `021c` §A15 needs a deviation note. |
| C | Defer A15 entirely | Leaves `<h1>Error</h1><p>{{.Error}}</p>` — the raw code as a headline — live on the tenant's own error surface. Rejected. |

**Never reflected:** `error_description` lives only inside the collapsed `<details>` in
attributable mode and is **omitted entirely** in unattributable mode (`021c` §A15 design
decision + RFC 6749 §4.1.2.1). The headline is a fixed human sentence from a table keyed by
`error`, never the code.

### E31 — where A16 renders

`021c` §A16: *"A16 is **not a new route**; it is the **login route (A1)** rendering a distinct
template when the machine carries a stored pending action that died with the session."* The only
session-death redirect that exists today is `handleAccount`'s gate → `/error?error=login_required`
(`account.go:28`).

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **One `session-expired` template rendered by `handleError` for `error=login_required`**, with *"Sign in and continue"* pointing at `/login?authRequestID=<live id>` **only when one is in scope**, and the pending-action line read from that stored row's `step`/`identifier` — never from a param | No new route (honours A16's *"not a new route / no `/expired` URL to bookmark"*), lands exactly where the real session-death redirect already goes, and reuses `032c`'s live-id discipline for the button. When **no** live id exists the banner + help slot still render and the primary button is **omitted** rather than pointed at a `/login` that would 404 (`032c` §8 Q7 eliminated that loop) — recorded as §15 C3. |
| B | Render it at `/login?authRequestID=<live>` when the session is dead (the literal `021c` route shape) | Closer to the drawing, but the actual trigger (`handleAccount`'s gate) never reaches `/login`, so the page would be unreachable from the place users hit it. |
| C | A dedicated `/expired` route | `021c` §A16 explicitly rules it out (bookmarkable dead URL, a second thing to keep in sync). |

`next=` is **never** read (`032c`'s no-`next=` rule, `021c` A16 attack 4). `prompt=none` renders
nothing (`021c` I5) — the engine's callback owns that path.

### E32 — the final nav order

`033` D11 made `accountNavItems()` *"the single list of routes that exist today; `032e` appends"*.

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **`032ed` writes the authoritative final order** (it lands last): Overview · Profile · Password · Identifiers · Passkeys · Authenticator app · Backup codes · Sessions · Connected apps · **Danger zone**, with Danger zone last | `022c` V8 mandates *"Danger zone = last item"*; `022b`/`022a`'s drawings all show the same order. One function, one list, one place to check — and `032ec`'s own `I14` (nav resolves to live routes) keeps both halves honest. |
| B | Each doc appends at the end as it lands | Produces a different order between the two merges and puts Danger zone in the middle until `032ed` lands. |

Danger zone additionally renders as a visually separated item (the `! Danger zone` label in the
drawings) rather than a plain `NavItem` — see §12.

---

## 3. Package & file layout

### Created

| Path | Contents |
| --- | --- |
| `modules/authn/internal/flows/account_sessions.go` | B8 (§6) |
| `modules/authn/internal/flows/account_apps.go` | B9 (§7) |
| `modules/authn/internal/flows/account_danger.go` | B10 Deactivate (§8) |
| `modules/authn/internal/flows/logout_extended.go` | A14's three actions (§9) |
| `modules/authn/internal/flows/scopes.go` | `scopeCopy` + `scopeRows` moved verbatim from `consent.go` (E27/A) |
| `modules/authn/internal/flows/session_expired.go` | A16's render (§11) |
| `modules/authn/internal/flows/errorpage.go` | the `ErrorPage` build — title/body tables + `handleError`'s two modes (§10, §11) |
| `libs/ui/templates/pages/error.html` | A15's one template, four shapes (§10) |
| `modules/authn/internal/flows/account_*_test.go`, `errorpage_test.go`, `account_totp_gate_test.go` | U1–U25 (§15 C28: the draft's `logout_extended_test.go`/`session_expired_test.go` were never created — A14's units live in `account_logout_test.go`, A16's in `errorpage_test.go`, U25's in `account_totp_gate_test.go`) |
| `cmd/asmita/account_sessions_integration_test.go`, `account_danger_integration_test.go`, `errorpage_integration_test.go` (+ I17 in `account_mfa_integration_test.go`) | I1–I17 (§15 C28: these rows drive the full HTTP stack — gateway + DSN trio — which only `cmd/asmita` has; `modules/authn`'s own integration tests use the DSN directly) |
| `libs/ui/templates/pages/account-sessions.html` | B8 |
| `libs/ui/templates/pages/account-apps.html` | B9 |
| `libs/ui/templates/pages/account-danger.html` | B10 |
| `libs/ui/templates/pages/session-expired.html` | A16 |

### Modified

| Path | Change |
| --- | --- |
| `modules/directory/contract/userwriter.go` | **appends** `Deactivate` (§4.1) — `032ea` owns the file; `032ec` appended B4's two methods |
| `modules/directory/internal/users/service.go` | implements `Deactivate` on the shared spine (`032ea` §5) |
| `modules/authn/internal/flows/interfaces.go` | `Deps` gains `GlobalRevoker contract.GlobalRevoker` + `Clients contract.ClientReader` (§4.2); `SessionRead contract.SessionReader` and `Revoker contract.SessionWriter` already shipped with `032ec` (S4c) under those names and are consumed, not re-added (§15 C15) |
| `modules/authn/internal/flows/stepup.go` | new `ActionSessionsRevokeAll` constant + its switch row + its `stepUpTitles` entry; four more titles (§12) |
| `modules/authn/internal/flows/account_authenticator.go` | **the only edit in a `033`-owned file** — `authenticatorVerifyPOST` gains the `StepUp.Check(ActionTOTPSetup)` block (§12, §18 Q5 = A). `033` §5.7 explicitly delegated the matching `stepUpTitles` row to `032e`; `032ec` §14 C4 delegated the caller here. Nothing else in `033`'s B6 is touched. |
| `modules/authn/internal/flows/account.go` | dispatch gains `/sessions`, `/apps`, `/danger`; `accountNavItems()` becomes the **final** order (E32/A); `accountHome` renders B1's panels list including the three new ones |
| `modules/authn/internal/flows/consent.go` | deletes `scopeCopy`/`scopeRows` (moved to `scopes.go`) — no behaviour change |
| `modules/authn/internal/flows/handler.go` | `/error` dispatch: `error=login_required` → A16, everything else → A15 (§10, §11) |
| `modules/authn/internal/flows/render.go` | `renderError` is rewritten to `ui.Render("shell-auth", "error", …)` with an `ErrorPage` payload — one funnel for all 108 `terminalError*` sites; **`flows/templates/error.html` is deleted** (§10) |
| `modules/authn/authn.go` | `Deps` gains the four readers/writers; passed into `flows.Deps` (`:222-236`) |
| `cmd/asmita/authn.go` | wires `directory` lifecycle + `opstorage` client reader beside the existing seams |
| `libs/ui/pages.go` | adds `AccountSessionsPage`, `AccountAppsPage`, `AccountDangerPage`, `SessionExpiredPage`, `ErrorPage` |
| `modules/authn/README.md`, `modules/directory/README.md` | §17 |

**Files deliberately untouched**: `webauthn/*`, `mfa/*`, `session/*` (all consumed through
contract seams), `opstorage/logout.go` (its allow-list check is *read*, never edited — §18 Q1),
`libs/ui` components (every part exists: `SessionRow`, `ConsentScopes`, `ConfirmDialog`, `Scope`,
`Table`, `Alert`, `EmptyState`), migrations `000001`–`000013`.

---

## 4. New seams (verbatim)

### 4.1 `directory/contract/userwriter.go` — the lifecycle write

```go
// Deactivate flips the subject's status to 'disabled' in ONE transaction with
// the outbox event and the audit row (STRUCTURE rule 3), and is idempotent:
// an already-disabled subject returns nil with no second event.
//
// It does NOT revoke sessions — authn owns containment (032ea §4.2's note
// applies here too); the caller (flows) pairs it with GlobalRevoker.
// It returns ErrUserNotFound for an unknown or already-deleted subject: a
// caller must never treat "no such account" as a successful deactivation.
Deactivate(ctx context.Context, tenantID, region, subject string) error
```

The `status` CHECK already permits `'disabled'` (`000002:13-14`) and no writer exists for it
today — grep-confirmed. The write is `UPDATE directory.users SET status='disabled', updated_at=now()
WHERE tenant_id=$1 AND id=$2 AND status <> 'deleted'` under the caller's tenant context, sharing
the `032ea` §5 `beginTx` spine with `UpdateProfile`.

### 4.2 `flows` — the four readers/writers on `Deps`

```go
// SessionRead is the B8/B9/A14 read surface (023a). A nil seam is
// deny-closed: the pages render their empty/error state, never a panic and
// never an empty table that reads as "you have no sessions".
// BUILT NAME (§15 C15): `032ec` (S4c) shipped this seam as `SessionRead`
// for B1's count before this slice built — consumed, not re-declared (two
// `contract.SessionReader` fields would be two names for one seam).
SessionRead contract.SessionReader

// Revoker is the per-row / bulk / grant revocation surface (023c).
// BUILT NAME (§15 C15): `032ec` shipped it as `Revoker` (B3/B4).
Revoker contract.SessionWriter

// GlobalRevoker is A14's "Sign out everywhere" and B10's containment
// (023c §7.6) — RevokeAllForSubject, subject-wide.
GlobalRevoker contract.GlobalRevoker

// ClientReader resolves the RP for A15's attributable mode (§10). It MUST
// return the client's REGISTERED redirect_uris so the "Return to …" href is
// an exact allow-list match, never a request value.
//
// DECLARED IN `modules/authn/contract`, NOT HERE (independent critic F3): the
// interface returns `Client`, so declaring it in `flows` would force `opstorage`
// to import `flows` — and `flows` already imports `opstorage` in four non-test
// files (`interfaces.go:13`, `consent.go:10`, `mfa.go:20`, `signin.go:16`), which
// is an import cycle and a build break. Both packages already import
// `authn/contract`, so the seam lives there and `flows.Deps` references it.
// FIELD NAME as built (§15 C15): `Clients`; the type stays contract.ClientReader.
Clients contract.ClientReader

// contract.Client (modules/authn/contract/client.go) — the A15 read model:
type Client struct {
	ClientID     string
	DisplayName  string
	RedirectURIs []string
	// PostLogoutURIs is deliberately NOT carried: nothing in this sub-design
	// reads it. The RP-initiated interstitial was **deferred by the user**
	// (§18 Q1 A, 2026-11-11), so this field is added by that future slice — and
	// it must then read the ENGINE's verdict through a seam, never re-derive the
	// post_logout_redirect_uri allow-list itself.
}
```

**Implementation** — `opstorage` satisfies `contract.ClientReader` with a **new, narrow, read-only
query**, not by widening `clientColumns` (`opstorage/client.go:19-23`), which the OP's own client
loading depends on:

```sql
SELECT client_id, display_name, redirect_uris
  FROM authn.clients WHERE tenant_id = $1 AND client_id = $2
```

`display_name` is **not** in `clientColumns` today — the column exists (`000009_authn_signin_steps.up.sql:36`,
added with `DEFAULT ''`) and is already read by `opstorage/signin.go:88` for consent copy, so this
is a second, smaller SELECT beside it. No change to `opstorage/logout.go`; `cmd/asmita/authn.go`
passes the `opstorage` storage into `authn.Deps` beside the existing seams.

---

## 5. Migration

**None.** `authn.sessions`, `authn.session_devices`, `authn.session_clients`,
`authn.grants`, `directory.users.status` and `authn.clients.redirect_uris`/`post_logout_uris`
all exist and are all that this doc reads or writes. The next free authn migration number
(`000014`) stays unused — recorded so `032eb`'s `000012` and `032ec`'s `000013` are not confused
with a gap.

---

## 6. B8 — sessions

`GET/POST /account/sessions`

**GET**
1. `SessionList.ListSessions(ctx, subject)` → `[]SessionSummary`.
2. Render `a-table` rows: `Device` (from `DeviceInfo.Family` + `OS`, e.g. *"Chrome · Windows"*),
   `Location` (`City, Country` when non-nil, *"Unknown"* when nil — E25/A; `nil` arrives when the
   existing **`authn.session.location.enabled`** key is `false` or the headers were absent —
   `session/store.go:604`/`:646`, so the tenant switch `022b` §B8 Q5 asks for is inherited, not
   built), `LastSeen`
   (`time.Since` → *"now"* / *"2 hrs ago"* / *"3 days ago"*), `Current` marker (*"This device ●"*).
3. `Current` row's action is **`Sign out`** (it ends this session → the sign-out confirmation),
   not `Revoke` (`022b` §B8: *"current session → sign-out confirmation"*).
4. `Revoke all other sessions` renders **only when** `len(sessions) > 1` (`022b`: *"hidden until
   another session exists"*), disabled-with-reason is **not** used — the button is absent.
5. Footer notes (fixed copy, verbatim from the drawing): *"Revoking this device signs you out
   immediately."* · *"Location is approximate (from IP)."* · help slot *"Need help? Contact your
   admin"*.

**States**: loading = `a-skeleton` table rows · empty = only the current session ⇒ per-row revoke
doubles as sign-out, bulk action hidden · error = per-row restore + `a-alert` with retry
(`022b` §B8 V2). No PII in notices.

**POST — per-row revoke** (`action=revoke`, `session_id`)

```
sameOrigin → Resolve (nil ⇒ 403, fault ⇒ 500)
→ SessionRevoker.Revoke(ctx, subject, session_id)
     ├ session_id does not belong to subject ⇒ 404 not_found   (never a silent success)
     └ ok ⇒ 303 /account/sessions?revoked=1   (PRG)
```
**No step-up** for a single other session — `022b` §B8: *"single other session → confirmation only,
no step-up in v1; current session → sign-out confirmation"* (NEW-3).

**POST — revoke all others** (`action=revoke_all`)

```
sameOrigin → Resolve → StepUp.Check(ActionSessionsRevokeAll)   ← E26/A
     need ⇒ 303 ?stepup=sessions_revoke_all
→ SessionRevoker.RevokeAllOthers(ctx, subject, sess.ID)
→ 303 /account/sessions?revoked=all   (PRG)
```
The button carries `a-confirm-dialog` (`022b`: *"step-up + `a-confirm-dialog`"*), Cancel = initial
focus.

**POST — sign out this device** (`action=sign_out`): `action=sign_out` reuses `handleLogout`'s POST
body — `Sessions.EndSession(ctx, sess.ID, "logout")` + `ClearCookie` + 303 `?state=signed_out` —
so there is **one** implementation of "end this session", not two.

**PII**: location is classified (STRUCTURE rule 7) and is shown **only** to the authenticated
subject on **their own** sessions — `ListSessions(subject)` is already subject-scoped, so a
cross-tenant/cross-subject read is impossible by construction (I11).

---

## 7. B9 — connected apps

`GET/POST /account/apps`

**GET**
1. `SessionList.ListGrants(ctx, subject)` → `[]GrantSummary`.
2. Per row: `ClientName` (fallback `ClientID` when the name is empty), **`scopeRows(Scopes)`**
   for the grouped plain-language summary (E27/A — the same words consent used),
   `AuthorizedAt`, `LastUsedAt` when non-nil.
3. Per row `Revoke access` button → `a-confirm-dialog` stating the consequence
   (*"You'll be signed out of {app} and it will lose access to your account."*).
4. Empty ⇒ `a-empty-state` *"No apps have access to your account"* (`022b` §B9 states row).

**States**: loading = list `a-skeleton` · error = row restore + `a-alert`.

**POST — revoke** (`action=revoke`, `client_id`)

```
sameOrigin → Resolve → StepUp.Check(ActionConnectedAppsRevoke)
     need ⇒ 303 ?stepup=connected_apps_revoke
→ SessionRevoker.RevokeGrant(ctx, subject, client_id)
→ audit authn.grant.revoked (in-tx, metadata-only: client_id, never the scopes' values)
→ 303 /account/apps?revoked=1   (PRG)
```
`022b` §B9 V5 mandates step-up for revoke; the constant and its title already exist
(`stepup.go:24`, and its title row is added in §12).

`LastUsedAt` is rendered **only when non-nil** (`022b` §B9: *"last-used depends on the build
dependency (Q6)"*) — a missing value renders an em dash, never a fabricated date.

---

## 8. B10 — danger zone (Deactivate only, E28/A)

`GET/POST /account/danger`

**GET**
1. Zone intro: `a-alert{Variant:"warning"}` — *"These actions affect your whole account. They are
   audited. Deactivate is reversible; ask an admin to re-enable you."* — the `022c` copy with the
   unshippable delete clause removed (§15 C1).
2. One card: **Deactivate account** — *"Temporarily disable sign-in. An administrator can
   re-enable you."* + `Deactivate` button.
3. **No Delete card, no pending state, no `restore_until`, no Restore action** — all deferred by
   `032e` Q4. Nothing on the page may promise them.
4. **No self-restore either (§18 Q2 = A, user 2026-11-11).** The card's wording is therefore *load-
   bearing*, not cosmetic: an administrator is the only re-enable path until M5.1. Self-restore
   would need an authentication path for an account whose sign-in was just revoked — what Deactivate
   removes — and an emailed reactivation link would have to trust a `verified=false` identifier
   (D-E5) to resurrect a deliberately disabled account, a harder risk class than `032eb` §9 Q2's
   recovery mail (where the mailbox *is* the factor). Nothing on the page promises self-service.
5. Help slot: *"Need help? Contact your admin"*.

**POST** (`action=deactivate`)

```
sameOrigin → Resolve → StepUp.Check(ActionAccountDeactivate)
     need ⇒ 303 ?stepup=account_deactivate
→ a-confirm-dialog, three stages exactly as 022c draws:
     consequences → step-up (already satisfied by the redirect above) → final confirm
     (destructive button NOT the default focus; Cancel prominent)
→ UserWriter.Deactivate(ctx, tenantID, region, subject)
      // directory, ONE tx (032ea §5 spine): UPDATE users SET status='disabled'
      //   + outbox row + audit row, all sharing one event_id (STRUCTURE rule 3)
      //   action  "user.status_changed"  resource_type "user"  resource_id <subject>
      //   subject outbox.SubjectUserStatus  ("iam.v1.user.status_changed")
      //   payload metadata-only + {"via":"self_service"} so the viewer can tell
      //   this apart from an admin disable. NO separate authn-side row.
→ GlobalRevoker.RevokeAllForSubject(ctx, subject)            // index O3 — deactivate ends sessions
      // authn's own in-tx audit from 023c rides this call's tx; it is NOT repeated here
→ ClearCookie(both session names)                            // 033 D19 sweep
→ 303 /logout?state=signed_out   (PRG — the A14-lite signed-out render)
```

**Ordering is load-bearing**: `Deactivate` commits **before** the revocation, so a revocation
fault leaves a *disabled* account (deny-closed — a half-applied deactivate that still allows
sign-in is the dangerous direction). A `Deactivate` failure short-circuits: no revocation, no
sweep, 500 with the account left `active` (`022c` §B10 states: *"failed transition leaves account
in safe state (deny-closed I4), never half-deletes"*).

**Why there is no `authn.account.deactivated` row** (independent critic F10): at the point the
drafted line sat, `Deactivate` had already committed and `GlobalRevoker` owns its own transaction —
there was **no open tx** for an `in-tx` audit to join, and rule 3 puts the audit with *the
mutation*. The mutation here is directory's status change, so the row rides directory's tx with
the action/subject pinned above (F9); `023c`'s revocation audit rides authn's. Two modules, two
rows, each in the tx that owns its write — never a floating row written after the fact. A
`Deactivate` failure short-circuits before the sweep (§8 ordering), so no cookie is cleared on a
failed deactivate either.

**Why `GlobalRevoker` and not `RevokeAllOthers`:** there is no "current" to keep — the user is
leaving. Index O3: *"otherwise a disabled account keeps working for its access-token TTL."*

**Disabled account cannot sign in** without any new check: `directory/contract.IdentifierResolver`
already resolves *"the tenant's ACTIVE user"* (`identifiers.go:11-14`), so a disabled subject
stops resolving at the first factor (I9).

---

## 9. A14 — logout, three escalating actions

`GET/POST /logout` — extends the `033` A14-lite handler (`account.go:99-144`) rather than
replacing it: the this-device path, the cookie sweep and the fault posture are unchanged.

**GET** (session resolves) — renders in the **account shell** with a session-count summary:

| Slot | Source |
| --- | --- |
| `Title` "Sign out?" | fixed |
| count line | `SessionList.ListSessions` → `len` — *"You're signed in on N devices."* (N=1 ⇒ *"You're signed in on 1 device."*) |
| **primary** `Sign out` | this device only — the `033` behaviour, unchanged |
| **secondary** `Sign out of other sessions` | `RevokeAllOthers` |
| **separated** `Sign out everywhere` | `a-alert{Variant:"warning"}` block: *"⚠ This signs you out on every device, including this one. This can take a moment."* |
| help slot | *"Need help? Contact your admin"* |

**GET** (no session) — unchanged `033` behaviour: the `shell-auth` signed-out render (no account
nav — its links would dead-end).

**POST** (`action` = `sign_out` | `sign_out_others` | `sign_out_everywhere`)

```
sign_out           → Sessions.EndSession + ClearCookie + 303 ?state=signed_out          (033, unchanged)
sign_out_others    → SessionRevoker.RevokeAllOthers(subject, sess.ID)
                     → 303 /account?notice=others_signed_out     (the user stays signed in HERE)
sign_out_everywhere→ GlobalRevoker.RevokeAllForSubject(subject)
                     → ClearCookie(both names) + 303 ?state=signed_out
```

All three are `sameOrigin`-checked, resolve-first (fault ⇒ **500 with no sweep** — `033`'s rule:
*a fault must never look like a successful sign-out*), and idempotent (an already-dead session
sweeps and 303s the same way — CVE-2025-12390).

**Latency honesty** (`021c` Q13): the everywhere block states *"This can take a moment."* before
the click; the response is a PRG, never a spinner that claims completion.

**RP-initiated interstitial** — **not built here, and now decided rather than pending**: §18 **Q1
= A (user, 2026-11-11)** defers it to its own slice (E29). What that leaves is a cookie pointing
at a session `zitadel/oidc` has already terminated — rejected server-side on the next request,
swept at the next `/logout` — against what building it here would cost: a second implementation of
a redirect allow-list, or a seam plus an intercept of an engine-mounted endpoint. Recorded in
§15 **C4** and in the index *Out of scope* table, so the deferral stays visible and the safe shape
(seam reuse only) travels with it.

---

## 10. A15 — auth error, two modes

`GET /error` and **every other flows error**. The bare `flows/templates/error.html`
(`<h1>Error</h1><p>{{.Error}}</p>` — the raw code as the page's only content, unbranded, no help
slot) is **deleted**, and `renderError` (`render.go:89-101`) is rewritten to render one
`libs/ui` page through `shell-auth` with branding, the help slot and `a-alert`. This matters
because `renderError` is the single funnel for **108** `terminalError`/`terminalErrorNoExit` call
sites, not just `/error` — rewriting it means A15's *human headline* rule holds for every error a
user can see, instead of leaving a second, uglier error surface behind.

**Why the headline rule matters here:** `error.html` puts `{{.Error}}` — the raw code — in the
page's body as its only sentence. `021c` §A15 forbids exactly that (*"human headline; NEVER the
error code"*) and RFC 6749 §4.1.2.1 says `error_description` is for the *client developer*, not the
end user.

### The three render shapes (one template, one `ErrorPage` struct)

```
TITLE  ← fixed map[string]string keyed by code; fallback "Something went wrong"
BODY   ← fixed human sentence for the code, or the caller's own constant description
```

| Shape | Who fills it | `Return to…` | `<details>` | `Back to sign in` |
| --- | --- | --- | --- | --- |
| **A16** (§11) | `handleError`, `code == "login_required"` | `Cancel` → `access_denied` (§11) | no | n/a |
| **A15 attributable** | `handleError`, any other code, **when a trusted `redirect_uri` is known** | → the exact registered `redirect_uri` | yes — engine-supplied `error`/`error_description` | no |
| **A15 unattributable** | `handleError` otherwise | **none** (terminal — attack 3/4) | no — `error_description` dropped entirely | no |
| **internal terminal** | `terminalError` / `terminalErrorNoExit` (108 sites) | no | no — the description *is* our own end-user copy and is shown as the body | live-aware, exactly as `032c` §8 Q7 built it |

```
handleError:
  code, desc := query(error), query(error_description)
  status := 400; code == "login_required" ⇒ 401          (unchanged, R9)

  code == "login_required" ⇒ render A16 (§11), return

  live := load authRequest from query authRequestID
          (absent / unknown / consumed / cross-tenant / expired ⇒ live = false)
  live ⇒ client := ClientReader.Client(tenant, row.ClientID)
  trusted := live && client found
             && exact string match of row.RedirectURI in client.RedirectURIs   ← from the ROW, not the query

  trusted ⇒ ATTRIBUTABLE
      Title  "You can't sign in right now"
      Body   "{client.DisplayName} couldn't complete the request."
      Return to {DisplayName}  →  href = row.RedirectURI?error=<code>&state=<row.state>
                                ← §15 C26: an `a-link` ON this rendered page (`021c:297` draws
                                  it, `021c:324` names it a link), not a server 303 — a redirect
                                  would bypass Title/Body/details/help, which is why §10 exists
                                ← §18 Q3 A′: `code` is a KNOWN code (unknown ⇒ unattributable
                                  above, so it is a fixed RFC 6749 enum), `state` is the STORED
                                  row's — and `error_description` is NEVER forwarded, because it
                                  is the one caller-controlled string and the button can only
                                  render behind a crafted URL carrying a live id (§18 Q6)
      <details>  error, error_description        (collapsed; developer audience)
      help slot
  else ⇒ UNATTRIBUTABLE (terminal, no outbound link)
      Title  "Something went wrong"
      Body   "We couldn't complete that request. Please try again, or contact your admin."
      help slot only — error_description is never rendered
```

**`access_denied` is neutral/amber, not red** (`021c` §A15 design decision): declining consent is
a valid choice. Red is reserved for `server_error` and genuine faults.

**`registeredRedirect` is an exact string match** of the **stored** `auth_requests.redirect_uri`
(`000001:44`) against `client.redirect_uris` — no prefix, no host comparison, no wildcard, and the
value never comes from a query parameter. Not an exact member ⇒ the whole `Return to…` button
disappears rather than pointing somewhere unsafe.

**What the outbound URL may carry (§18 Q3 A′):** `error` **only when it is a code in the fixed
title table** — an unknown code already falls to the unattributable branch above, so the value is
a closed RFC 6749 enum, never caller text — plus `state` read from the **stored row** (the RP
needs it to correlate; `zitadel/oidc`'s `AuthResponseURL` sends the same pair). **`error_description`
is never forwarded.** It is read from the query, it is free text, and it is the only string in this
branch that would leave our origin under an attacker's control: nothing legitimately feeds `/error`
(§18 Q6), so the button can only appear behind a crafted URL holding a valid live `authRequestID`
— and forwarding that text would put attacker prose on a **real registered RP's** callback, using
our domain as the springboard. RFC 6749 §4.1.2.1 agrees it belongs to the client developer, not
the end user — the same reason §11's gates drop `error_description=Sign in first.`. On **our**
page it is unaffected: `<details>` still shows `error` and `error_description` collapsed, per
`021c` §A15.

**Status**: `handleError` maps the code as today (`login_required` ⇒ 401, everything else ⇒ 400);
`terminalError*` keeps whatever status its caller passes (404 for expired rows, 403, 400, 500 …).
A15 never answers 200.

**Never reflected**: the headline and body come from fixed tables; a caller's `desc` reaches the
page only when it is one of this package's own constants. An unknown code falls into the
unattributable branch with the generic copy.

**Reachability (§18 Q6 = A, decided 2026-11-11):** nothing in the repo passes a live
`authRequestID` to `/error` today — `provider.go:43-52` configures no error endpoint, and both of
our own gates (`account.go:28`, `reauth.go:34`) send only `error=login_required`, which A16 owns.
`zitadel/oidc`'s own error path cannot feed it either: `TryErrorRedirect` (`op/error.go:86`) builds
from `authReq.GetRedirectURI()` and goes **straight to the RP**, or answers `400` from the engine.
So the attributable branch is **built, tested and correct, but reachable only by a crafted URL
carrying a valid live `authRequestID`** — a deliberate decision (§18 Q6 = A, wireframe fidelity),
recorded here and in §15 C8 so it is never mistaken for a path a normal user walks. The same
statement covers **§11's live-id branch**.

---

## 11. A16 — session expired / continue

`021c` §A16 resolves A16 as *"not a new route; the login route rendering a distinct template"* —
so no `/expired` URL exists to bookmark. In this codebase the only real session-death redirect is
`handleAccount`/`reauth`'s unauthenticated gate → `/error?error=login_required`
(`account.go:28`, `reauth.go:34`), and bare `/login` without a live id 404s (`032c` §8 Q7). So
**A16 renders from `handleError` when `code == "login_required"`** (E31/A) — same discipline, one
template, and the deviation from `021c`'s "the login route" sentence is recorded as §15 C8.

```
a-alert{role:"alert"}  "Your session has expired"       ← focus on load (WCAG 2.4.3)
"Sign in again to continue where you left off."

if a live authRequestID is in scope:
    "You were about to: <stored action label>"          ← from the ROW, never a param (attack 4)
        identifier ⇒ "sign in"
        credential ⇒ "sign in"
        mfa        ⇒ "finish signing in"
        consent    ⇒ "approve this app's access"
        done       ⇒ "finish signing in"
    [==== Sign in and continue ====]  → /login?authRequestID=<same id>
                                        (preserves the row's state / nonce / code_challenge)
    [ Cancel ]  → href = the row's registered redirect_uri?error=access_denied&state=<row.state>
                  (same exact-match rule and same A′ payload as §10 — a declined interaction,
                  not a fault; §15 C26: an `a-link` on the rendered page, not a server 303)
else:
    (no primary button, no Cancel — a bare /login 404s, 032c §8 Q7)
    "Return to the app you were using and try again."
help slot
```

- **The pending action is read from the stored `auth_requests` row** (`021c` §A16 attack 4).
  `next=` is never read.
- **`prompt=none` renders nothing** (`021c` §A16 I5): the engine's callback owns that path and
  returns a bare `error=login_required` redirect (`032c` D28).
- **No stored action ⇒ no buttons** — `021c` §A16's *Empty* state says *"no stored action → plain
  A1"*, but plain A1 404s here, so the honest render is the banner + help slot with no dead link
  (§15 C3).
- **Invalid/absent stored state ⇒ §10's unattributable A15**, not a raw code (`021c` §A16 *Error*
  state).

**Entry-point change**: `handleAccount`'s and `reauth`'s gates keep redirecting to
`/error?error=login_required` but **drop `error_description=Sign in first.`** — A16's own copy
replaces it, and a query-carried description is exactly what §10 must not reflect.
`signin_test.go:583` currently asserts that string; it is updated in §13 (U20).

---

## 12. Step-up titles, nav, defaults

| Item | Value |
| --- | --- |
| New constant | `ActionSessionsRevokeAll = "sessions_revoke_all"` + one row in `DefaultStepUpChecker`'s switch (`stepup.go:59-60`) |
| `stepUpTitles` additions | `ActionSessionsRevokeAll: "before signing out your other sessions"` · `ActionConnectedAppsRevoke: "before revoking an app's access"` · `ActionAccountDeactivate: "before deactivating your account"` · `ActionAccountDelete: "before deleting your account"` (declared now, **no caller** — the constant and title exist so `032ed`'s successors do not have to reopen the table; recorded §15 C5) |
| **`ActionTOTPSetup` gate — BUILT (§18 Q5 = A, 2026-11-11)** | `ActionTOTPSetup: "before adding your authenticator app"` **plus** `StepUp.Check(ActionTOTPSetup)` in `authenticatorVerifyPOST` — both halves are mandatory: `stepup.go:108` drops any action whose `stepUpTitles` row is empty (`st.Action == "" || stepUpTitles[st.Action] == ""` ⇒ no modal), so a check without the title would redirect to `?stepup=totp_setup` and render nothing — a loop. The check mirrors `authenticatorRemovePOST`'s block (`account_authenticator.go:188-196`) exactly: `err != nil` ⇒ log + 500 (never "step-up not required"), `need` ⇒ 303 `?stepup=totp_setup`, else fall through to `ConfirmEnrolment`. **Closes `032ec` §14 C4** and satisfies `033` §5.7's delegation — *"`stepUpTitles` gets a row per action as its consumer ships (`032e` appends for A13's full set)"*. |
| `accountNavItems()` final order | Overview · Profile · Password · Identifiers · Passkeys · Authenticator app · Backup codes · Sessions · Connected apps · **Danger zone** (last, rendered as the separated `! Danger zone` item) — `032ec` inserts Profile→Passkeys at positions 2–5, `032ed` appends the last three |
| `accountHome` panels | gains Sessions / Connected apps / Danger-zone panels so the landing page's links stay a complete set (`033` D11's no-dead-links rule) |
| Rate limits | none new — B8/B9/B10 are session-gated POSTs behind `sameOrigin` + step-up; adding a limiter would be a fourth instance with no abuse pattern to justify it (priority/scope §2) |
| PII | B8's location shows only on the subject's own rows; audit payloads carry ids (`session_id`, `client_id`, `subject`) and never location, device strings, scope values or the error description |
| Deny-closed | every nil seam ⇒ the page's error state or a 500, never an empty table that reads as "no sessions"; every `Revoke*` that matches nothing ⇒ 404, never a fake success |

---

## 13. Test plan (enumerated)

### Unit

| id | Assertion |
| --- | --- |
| **U1** | B8 renders `This device ●` on exactly the row whose `Current` is true, and that row's action is `Sign out`, not `Revoke`. |
| **U2** | B8 renders `Location` as `City, Country` when non-nil and `Unknown` when nil; a `nil` location never renders an empty cell. **U2a:** the `nil` case is driven by the existing `authn.session.location.enabled=false` as well as by absent headers — assert B8 shows `Unknown` (never blank, never the source value) in both, and that the *"Location is approximate (from IP)."* note still renders (E25/A keeps the note as `022b:233` draws it — fixed copy, §18 Q4 = A). |
| **U3** | B8 hides `Revoke all other sessions` when there is exactly one session; shows it when there are two. |
| **U4** | B8 revoke-all without fresh auth ⇒ `?stepup=sessions_revoke_all` and `RevokeAllOthers` never called (E26/A). |
| **U5** | B8 per-row revoke of another session ⇒ **no** step-up check at all (`022b` NEW-3) — assert `StepUp.Check` is not called. |
| **U6** | B8 revoke of a `session_id` not owned by the subject ⇒ 404 and `Revoke` never called. |
| **U7** | B9 renders `scopeRows(Scopes)` — `offline_access` shows *"Stay signed in"*, and an unknown scope shows its raw name with no description, never dropped (E27/A). |
| **U8** | B9 hides `LastUsedAt` when nil (em dash), renders it when set. |
| **U9** | B9 revoke without step-up ⇒ `?stepup=connected_apps_revoke`, `RevokeGrant` never called. |
| **U10** | B10 renders **no** Delete card, no `restore_until`, no Restore — a reflection assertion over the page type (E28/A, `032e` Q4). |
| **U11** | B10's intro copy does not contain the words *"grace period"* or *"purge"* (nothing promises a deferred feature). |
| **U12** | B10 `Deactivate` failure ⇒ `RevokeAllForSubject` **not** called and the cookie not swept (ordering, §8). |
| **U13** | B10 without step-up ⇒ `?stepup=account_deactivate`, `Deactivate` never called. |
| **U14** | A14 GET shows all three actions with `Sign out everywhere` inside its own `a-alert` warning block carrying *"This can take a moment."* |
| **U15** | A14 `sign_out_others` ⇒ `RevokeAllOthers(subject, currentID)` and **the session is not ended** (the user stays in); `sign_out_everywhere` ⇒ `RevokeAllForSubject` + cookie sweep. |
| **U16** | A14 with no session ⇒ the `shell-auth` signed-out render and **no** account nav (033 behaviour preserved). |
| **U17** | A15 attributable: a live row whose stored `redirect_uri` is an exact member of `client.RedirectURIs` ⇒ the `Return to {name}` href is **that exact string** (built from the row, not the query), and `error_description` appears only inside `<details>` — **and never in the outbound href** (§18 Q3 A′: the href is `?error=<known code>&state=<row state>` only). |
| **U18** | A15 unattributable: absent id, unknown/consumed/cross-tenant/expired row, a client that does not resolve, **or** a stored `redirect_uri` that is not an exact registered member ⇒ generic copy, **no** outbound link, `error_description` absent, headline ≠ the raw code (all five inputs → byte-identical render). |
| **U19** | A15 `access_denied` renders the warning/amber variant, not danger (neutral choice). |
| **U20** | A16: a live id ⇒ the primary button + the stored-step label; no live id ⇒ **no** primary button and no `Cancel`, and the page still renders the banner + help slot (E31/A, §15 C3). |
| **U21** | `flows/templates/error.html` no longer exists, and `terminalError` renders through `ui.Render` with a **human headline** (never the raw code as the page's sentence), the help slot and the branded shell — the A15 headline rule holds for all 108 `terminalError*` call sites, not just `/error`. |
| **U22** | An internal terminal error keeps its **caller's** status (404/403/400/500 unchanged) and shows its own constant description as the body; `Back to sign in` is present only when the id in scope resolves to a live row — the `032c` §8 Q7 behaviour of `signin_test.go:573`/`:598` is preserved, and the `signin_test.go:623` "template set lacks the page ⇒ 500, nothing written" proof is re-pointed at a `libs/ui` page set missing `error`. |
| **U23** | A15's `Return to…` href is derived from the **stored row's** `redirect_uri`; a request carrying `?redirect_uri=https://evil.example/` (or any other query form) changes the render not at all. **U23a:** with `?error=access_denied&error_description=<script>…</script>&authRequestID=<live>`, the button still renders (known code + live row) but the href contains **neither** that description nor any query-derived string — assert `strings.Contains(href, "error_description") == false` and that `state` equals the stored row's. **U23b:** an unknown `error` code ⇒ unattributable, no button at all. |
| **U24** | A16's `Cancel` carries `error=access_denied` (not `login_required`) and renders only when the row's stored `redirect_uri` is an exact registered member; otherwise the button is absent. |
| **U25** | `stepUpTitles[ActionTOTPSetup]` is **non-empty** (*"before adding your authenticator app"*) — asserted directly, because `stepup.go:108` silently renders no modal for an empty title, which would turn the new gate into a redirect loop. **U25a:** `authenticatorVerifyPOST` with a stale session ⇒ 303 `?stepup=totp_setup` and `ConfirmEnrolment` **not** called. **U25b:** with a fresh session ⇒ `ConfirmEnrolment` runs (no redirect). **U25c:** `Check` returning `err != nil` ⇒ 500, never *"step-up not required"* (`033` D12's fault rule). |
| **U26** | The fixed help slot renders verbatim on all four pages this slice owns — B8 (after the two footer notes), B9 (after the rows **and** in the empty state), B10 (below the card), A14 (below `Cancel`): `Need help? Contact your admin` (§6 step 5, §8 step 5, §9 slot table; `022` C8 fixes the position — *"content varies, position does not"*). Asserted in `TestSessionsCurrentRowIsSignOut` (U1), `TestAppsEmptyState`, `TestDangerZoneHasNoDeleteOrRestore` (U10) and `TestLogoutConfirmShowsAllThreeActions` (U14) (§15 C34). |
| **U27** | D14 (`033`) on every page this slice gates: `GET /account/{danger,sessions,apps}?stepup=done` renders the fixed **"Confirmed. Continue your action."** notice and **no** `reauth-form` modal — the resume-after-reauth contract the live walk found missing on all three (§15 C37). `TestStepUpDoneNoticeRendersOnSlicePages`. |

### Integration (`//go:build integration`)

| id | Assertion |
| --- | --- |
| **I1** | B8 lists both of a subject's sessions with `Current` on the right row; a second subject's sessions never appear (subject scoping). |
| **I2** | B8 per-row revoke ⇒ that row is gone and `SessionReader` no longer returns it; a second revoke ⇒ 404. |
| **I3** | B8 revoke-all ⇒ exactly the current session survives; `RevokeAllOthers` with no other sessions is a no-op returning success. |
| **I4** | B8 location is rendered from the stored `Location` and appears only on the caller's own rows (PII, STRUCTURE rule 7). |
| **I5** | B9 lists the grants written by a completed OIDC consent; revoke ⇒ `GrantCovers` no longer reports that client covered, and `authn.grant.revoked` is audited once (§15 C27). |
| **I6** | B9 revoke cross-subject ⇒ 404, no grant removed. |
| **I7** | B10 `Deactivate` ⇒ `directory.users.status='disabled'` **and** one outbox event **and** one audit row in the same tx; a second deactivate ⇒ no second event (idempotent). |
| **I8** | B10 ⇒ the subject's sessions are gone (`SessionReader` empty) and `RevokeAllForSubject` ran (index O3 proof). |
| **I9** | B10 ⇒ the subject can no longer sign in: `IdentifierResolver.ResolveSubject` returns `ErrUserNotFound` for their identifier (deny-closed, no new check). |
| **I10** | A14 `sign_out_everywhere` ⇒ zero sessions remain and the cookie pair is swept; `sign_out_others` ⇒ the current session is still resolvable afterwards. |
| **I11** | A14 store fault (injected) ⇒ 500 **with no cookie sweep** — a fault never looks like a successful sign-out (033 rule). |
| **I12** | A15 with a real registered `redirect_uri` ⇒ a **400 page whose `Return to {name}` href is exactly that URI**, carrying `error` **and the stored `state`, and never `error_description`** (§18 Q3 A′); with a non-registered one ⇒ the same 400 rendered **unattributable, with no link at all**. Assert the full href string, not just its prefix (§15 C26 — the draft's *"303 … `Location`"* was wrong: §10's shapes table puts the control on the page and `021c:324` names it an `a-link`). |
| **I13** | A16 with a live `auth_requests` row ⇒ **401** with the stored-step label and a primary link to that same id; with a consumed row ⇒ unattributable, no link (§15 C29 — §10:630-632 pins `login_required` ⇒ 401 and *"A15 never answers 200"*; the draft's *"200"* contradicted its own algorithm). |
| **I14** | Nav: every item in the final `accountNavItems()` resolves to a live route, and Danger zone is last (E32/A, `033` D11). |
| **I15** | The real gate redirect answers **302** with a `Location` of exactly `/error?error=login_required` (code only — `error_description=Sign in first.` **removed** from the gate), and following it renders A16's banner + help slot at **401** with no raw code and no `Sign in first.` string anywhere; `/error?error=server_error&error_description=<script>alert(1)</script>` renders unattributable at **400** with that description absent from the body entirely (statuses per §10:630-632). |
| **I17** | **The `ActionTOTPSetup` gate end to end (§18 Q5 = A)** — a session whose `AuthTime` is older than `stepUpFreshness` POSTs `action=verify` ⇒ 303 `Location` contains `stepup=totp_setup`, the factor is **not** enrolled; complete `POST /reauth` with the password, re-POST `action=verify` ⇒ enrolled. Mirrors `033`'s `TestAuthenticatorRemoveStepUp` for the setup direction, and is the only new test the gate requires (the three existing `/account/authenticator` tests are unaffected — §18 Q5). |
| **I16** | **The `022b` §B8 Q5 chain, end to end (§18 Q4 = A):** with `authn.session.location.enabled=false` on the tenant, `GET /account/sessions` renders **every** row's location cell as `Unknown` — proving `flows` passes the request-scoped `Effective` (G1's middleware → `r.Context()` → `session.New`'s `effectiveFromContext`) all the way into `ListSessions`, which is the one link no unit test covers. With the key `true` (default) the same request renders `City, Country`. |

### Migration replay

None — this doc ships no migration (§5).

---

## 14. Verify record

| Check | Command | Result | When |
| --- | --- | --- | --- |
| build + vet + lint + boundary + unit | `PATH="$PATH:$(go env GOPATH)/bin" make check` | **exit 0**, 0 lint issues (re-run after the C37 fix + U27; `.tmp/check-final.log`) | 2026-11-19 |
| integration (DSN trio) | `make test-integration` | **exit 0**, 0 `FAIL` (`.tmp/integ-final.log`) | 2026-11-19 |
| docs links | `make docs-links` | **exit 0**, 484 links (class L: 193, class C: 291; `.tmp/docs-final.log`) | 2026-11-19 |
| B8/B9 proof | sign in on two browsers → revoke one from the other → it is dead; revoke an app → `GrantCovers` says no | **live walk** (`.tmp/walk-032ed.log`, tenant `walk`, real Postgres; evidence `.tmp/s4d-{b8,b9,b9b}.html`): two sign-ins → active **2**; `GET /account/sessions` 200 with **rows=2, exactly one `This device ●` badge, both session ids rendered, help slot** → `POST action=revoke&session_id=<B>` 303 `?revoked=1` → B row `active=f, ended=t, end_reason=revoked`, **B `GET /account` → 302 `/t/walk/error?error=login_required` (dead)**, A down to rows=1/badges=1. B9: grant written by A's code exchange (`POST /t/walk/oauth/token` **200**) → apps page lists **Walk SPA** + help → `POST action=revoke&client_id=walk-spa` 303 `?revoked=1` → **empty state "No apps have access to your account"**, active grants **0**, audit `authn.grant.revoked` **once** (`subject=walk-spa`, `actor=<subject>`, payload `{}`); **re-verify → consent re-asked, not skipped** = `GrantCovers` false | 2026-11-19 |
| B10 proof | Deactivate → sessions gone, sign-in refuses, status `disabled`, one outbox + one audit row | **live walk** (`.tmp/s4d-b10*.html`): danger GET 200 (confirm copy + button + help, **0 "Delete" mentions**) → stale POST 303 `?stepup=account_deactivate` → modal GET 200 (title `Confirm it&#39;s you before deactivating your account`) → `POST /reauth` 303 `?stepup=done` → **notice "Confirmed. Continue your action."** (the C37 fix, live) → real POST 303 `/logout?state=signed_out` → **`status=disabled`**, active sessions **0** (`revoked|5`, `logout|2`), F dead (302 `login_required`), **outbox exactly 1** `iam.v1.user.status_changed` (payload `{"via":"self_service","action":"user.status_changed","status":"disabled",…}` metadata-only), **audit exactly 1** `user.status_changed` (same payload, **0 rows containing the address**); sign-in refusal with the **correct** password → 303 back to `/login` (no code issued), generic "incorrect.", **0 sessions minted**; server log **0 ERROR / 0 panic** | 2026-11-19 |
| A14 proof | three actions each demonstrably distinct (here / others / everywhere) | **live walk** (`.tmp/s4d-a14-{1,2,e}.html`): 2 sessions → `GET /logout` shows **"You're signed in on 2 devices."** + all three actions + the everywhere note → **others** 303 `?notice=others_signed_out`, survivor = current id, other dead → **N=1 page shows "You're signed in on 1 device."** (singular — F3/C36 live evidence) → **here** 303 `?state=signed_out`, survivor = the *other* session (current dead) — distinct from others → **everywhere** 303 `?state=signed_out`, active **0**, both remaining jars dead | 2026-11-19 |

## 15. Corrections & deviations

| # | Item | Disposition |
| --- | --- | --- |
| **C1** | **`022c` §B10 draws two cards (Deactivate + Delete); v1 renders one**, and the zone intro drops the delete/grace clause | **`032e` §8 Q4, 2026-11-11.** `spec.md` §5.1 `B-danger` stays unmet; `022c` gets a deviation note in §17. Nothing on screen may promise the deferred flow. |
| **C2** | **A15's `Return to …` and A16's `Cancel` reopen `032c` §8 Q7 #4** (no exit link on `/error`) for those two branches only | **Resolved 2026-11-11 — §18 Q3 = A′ (user).** Narrow and now confirmed: the id is loaded and checked live and the destination is an exact member of the registered `redirect_uris`, taken from the **stored row** and never from a query value, so the untrusted-query objection does not apply *to these branches*; every other error path keeps `terminalErrorNoExit`. **A′ adds the tightening:** the outbound URL carries `error` (known code only) + `state` (stored row) and **never** `error_description`, removing the one caller-controlled string from a link that can only render behind a crafted URL. Applied to **both** branches — §10 and §11's `Cancel`. |
| **C3** | **A16 renders no primary button when no live `authRequestID` is in scope** | The wireframe always draws one; pointing it at a bare `/login` would 404 and recreate the dead-end loop `032c` §8 Q7 removed. The banner + help slot still render. |
| **C4** | **The RP-initiated logout interstitial is not built here** | `033` §7.2 L2 handed it over. **Resolved 2026-11-11: §18 Q1 = A — deferred by the user to its own slice.** Recorded here *and* in the index *Out of scope* table so the deferral is a decision, not an omission, and so the constraint travels with it: when it is built, reuse the engine's post-logout verdict through a seam — a second implementation of that allow-list is an open-redirect reintroduction. |
| **C5** | **`ActionAccountDelete` gets a constant + title but has no caller** | Declared so the deferred Delete flow (`032e` Q4) does not reopen `stepUpTitles` later; `DefaultStepUpChecker`'s switch already lists it. No code path reaches it. |
| **C6** | **`022b` §B8 Q5's "tenant policy can disable" location key is deferred** | **Retracted 2026-11-11 — §18 Q4 = A.** Nothing was deferred, so **there is no deviation** and `022b` §B8 needs no correction: the key `authn.session.location.enabled` exists (`token/policy.go:44`/`:177`, default `true`), is read in the read model (`session/store.go:604`/`:646`, `023a:501`'s spec) and is integration-tested (`store_integration_test.go:302-315`); B8 inherits it and only renders the resulting `nil` as `Unknown` (`U2`/`U2a`). The row stays visible rather than deleted because it records **why** the draft's premise was wrong: E25/A had said *"register it later, one line at the render site"* and E25/B proposed a second key `authn.sessions.show_location` — both struck (`023:200` already owns the concept). **No `032ed` code is added for this.** |
| **C7** | **`ActionTOTPSetup` is left ungated unless §18 Q5 is answered *yes*** | **Resolved 2026-11-11 — §18 Q5 = A (user): gate it.** The constant (`stepup.go:21`) and its switch row (`:59-62`) already existed but there was no title and no caller, so `authenticatorVerifyPOST` completed TOTP enrolment while its sibling `remove` was gated — the **escalating** action unguarded and the **reducing** one guarded, the wrong way round for `021c` §A13. Both halves are now built (§12): the `stepUpTitles` row (required — `stepup.go:108` renders no modal for an empty title) and the `Check` call mirroring `:188`. **No existing test changes** — see §18 Q5 for the three-file check that disproved the draft's cost claim. |
| **C8** | **A15's attributable branch is specified and unit-tested but unfed in v1** | **Resolved 2026-11-11 — §18 Q6 = A (user): build it.** No caller passes a live `authRequestID` to `/error`, and none ever will through the engine — `TryErrorRedirect` (`op/error.go:86`) goes to the RP's own `redirect_uri` or answers `400` from the engine, and `provider.go:43-52` sets no error endpoint. So the draft's *"the OIDC error redirect will need it"* rationale is **disproved and struck**; the surviving justification is wireframe fidelity (`021c` §A15 draws two modes). Built, tested, reachable only by a crafted URL with a live id — stated openly in §10 rather than implied. **P4's "posed" item is closed by this row.** |
| **C9** | **A16 renders from `/error`, not from `/login` as `021c` §A16's route sentence says** | The only real session-death redirect in the codebase is the `/account` + `/reauth` gate → `/error?error=login_required` (`account.go:28`, `reauth.go:34`), and bare `/login` without a live id 404s (`032c` §8 Q7). No new route is created either way, which is what `021c`'s *"not a new route / no `/expired` URL to bookmark"* is protecting. |
| **C10** | **`ClientReader` was declared in `flows` returning `flows.Client`, with `opstorage` named as its implementer** (independent critic F3, MAJOR) | **Impossible as drafted:** `opstorage` importing `flows` closes a cycle (`flows` imports `opstorage` in four non-test files), so it cannot compile. The seam moved to **`modules/authn/contract`** — both packages already import it — and `opstorage` now satisfies `contract.ClientReader` with a **new narrow SELECT** (`client_id, display_name, redirect_uris`) rather than a widened `clientColumns`, which the OP's own client loading depends on. `display_name` was never in `clientColumns` (`opstorage/client.go:19-23`) despite the doc's *"already loads"* claim; the column exists (`000009:36`) and `signin.go:88` already reads it for consent copy. `cmd/asmita/authn.go` still does the wiring (§3 line unchanged in intent). |
| **C11** | **"118 `terminalError*` call sites" was 108** (independent critic F5) — 96 `terminalError` + 12 `terminalErrorNoExit`, non-test | Corrected at all four sites plus U21. Behaviour is unaffected (`renderError` is the funnel either way), but the round-1 record claimed every citation had been re-verified against HEAD, so the count is restated rather than quietly amended. |
| **C12** | **The `authn.account.deactivated` audit was written after `Deactivate` had committed — "in-tx" with no tx** (independent critic F10, MINOR) | Dropped as a separate row. The mutation is directory's status change, so its audit rides **directory's** tx with `action="user.status_changed"` / `subject=outbox.SubjectUserStatus` / `via:"self_service"` (F9), and `023c`'s revocation audit rides authn's. Two modules, two rows, each in the tx that owns its write. |
| **C13** | **New `recordMutation` call site had no pinned event subject** (independent critic F9) | `Deactivate` pins `outbox.SubjectUserStatus` (`iam.v1.user.status_changed` — already in the M1.7 catalog, `directory/internal/outbox/subjects.go:16`). No new subject is added. |
| **C14** | **Citation drift** (independent critic F11): `account.go:92-141` and `opstorage/logout.go:143` | Fixed: `handleLogout` is `account.go:99-144` (the comment is `:93-98`); `logout.go:140-143` is only the *comment* naming the engine's allow-list check — the validation itself runs in `zitadel/oidc`, so §18 Q1 now says *"re-implement the engine-side check"*, not *"duplicate `:143`"*. |
| **C15** | **`flows.Deps` field names and ownership vs §4.2's declarations** (build) | §4.2 declared `SessionList`, `SessionRevoker`, `GlobalRevoker`, `ClientReader`; the build has `SessionRead` (`interfaces.go:216`), `Revoker` (`:222`), `GlobalRevoker` (`:226`), `Clients` (`:231`). `SessionRead`/`Revoker` were shipped by `032ec` (S4c) for B1's count and B3/B4 **before** this slice built, so this slice consumes them — two `contract.SessionReader` fields would be two names for one seam. `GlobalRevoker` (consumed only by A14 + B10) and `Clients` (only by A15) are this slice's additions. §4.2's block and §3's Modified row corrected to the built names. |
| **C16** | **`ListSessions` is active-only** (build) | The contract (`contract/session.go:46`) does not pin ended-handling, and `contract.SessionSummary` carries **no ended marker** — a history row would render as a live session with no way to say otherwise. `store.go:783` passes `includeEnded=false` (`:618`), so B8 only offers Revoke on a session that exists now and A14's count counts devices, not history (comment cites this row at `store.go:779-784`). |
| **C17** | **The `Current` marker needs a request-scoped id: `session.WithCurrentSessionID`** (build) | §6 says the row whose `Current` is true renders `Sign out` instead of `Revoke`, but nothing in the read model knows *which* session the caller is on. `flows` is the only layer holding the resolved session id, so both `ListSessions` callers stamp it on the context first — `account_sessions.go:56` (B8) and `account.go:244` (A14) — and the store marks that row (`store.go:121-124`). Proven by `account_centre_test.go:118` (cites this row), `store_test.go:80`, and the store integration tests. |
| **C18** | **A15's `Return to …` and A16's `Cancel` share one exact-match helper** (build) | Both hrefs are built from the **stored row** (`row.RedirectURI` + `error` + `state`, never `error_description` — §18 Q3 A′) and both are byte-exact-matched against the registered `redirect_uris` by `errorpage.go`'s `exactMember` (`:194`, called at `:167`), because §11 says *"same exact-match rule as §10"* — one helper serves both branches rather than two copies of an open-redirect control. |
| **C19** | **`navCurrent` maps `error`/`session-expired` to `/login` so the shell hides a dead link** (build) | shell-auth's "Back to sign-in" points at bare `/login`, which 404s without a live id (`032c` §8 Q7); `render.go:67-72` returns `/login` for those two pages so the shell marks it current and hides it (an unknown page marks nothing, `:59-75`), and an unhidden `/recover` stays live. Account pages pass their route through `accountPage`'s `current` (`account.go:88`); `logout-confirm` passes `""` — no nav item corresponds to it. Cited at `render.go:70`. |
| **C20** | **B8's table markup is hand-written in the template, not `ui.Table`** (build) | `ui.Row.Cells` is `map[string]string` (`display.html:29` renders cells as strings), so it cannot carry B8's per-row POST form + `This device ●` badge + confirm dialog. The template assembles the same classes by hand with full a11y parity — `a-table-wrap` + `role="region"` + `tabindex="0"` + `<caption>` + `th scope` (`account-sessions.html:6-14`) — so the wireframe's `a-table` contract holds. Cited at `pages.go:400-403`. |
| **C21** | **`Deactivate`'s idempotency is visible in the row count** (build) | §4.1 pins *"an already-disabled subject returns nil with no second event"*. The UPDATE's WHERE pins `status='active'` with `RETURNING id` (`users/service.go:344-346`); on `ErrNoRows` a status probe distinguishes already-`disabled` (`:360` `return nil // already deactivated — no second event`) from absent/deleted (`ErrUserNotFound` — never a successful deactivation), so a repeat POST writes no second outbox row and no second audit — I7 proves it. The comment (`:326-328`) pins the intent: idempotency *"visible in the row count instead of being re-derived from a timestamp"*. |
| **C22** | **B10's fault posture: status change first, containment second** (build) | `Deactivate`'s `directory.users.status` write commits first and `GlobalRevoker` runs after (its own tx); a containment fault after a committed disable renders the page's alert and keeps the caller signed out — a failed containment on a disabled account is safe, the reverse is not. `account_danger.go:60-63` (ordering), cited at `:102`. |
| **C23** | **S4d adds no `cmd/asmita` production wiring** (build) | Every §4.2 value already flows through `authn.Deps`: `SelfUsers` (the `032ea` directory edge, `cmd/asmita/authn.go`) carries `Deactivate` because the contract append rides the existing `UserWriter` instance, and `sessions`/`store` are authn-internal. The only S4-era `cmd/asmita/authn.go` diff is S4a's directory edge — S4d's production diff there is nil (its `cmd/asmita` additions are test files only). |
| **C24** | **A14's h1 is template-owned; the no-session branch keeps `033`'s render byte-for-byte** (build) | The confirm renders in the **account shell** with `<h1>Sign out?</h1>` from `logout-confirm.html:2` while `Page.Title` carries the same string for `<title>` (`account.go:165`) — `ui.Page` has no heading slot, so no `libs/ui` field was added. The no-session branch keeps `033`'s `signed-out` render unchanged (U16); noted in §16 rather than silently fixed. |
| **C25** | **A15's headline comes from a fixed table, never the code** (build) | `021c` §A15's *"human headline; NEVER the error code"* is implemented as `errorpage.go`'s known-code → title/body map with a generic fallback for unknown codes, so an unregistered code renders byte-identical generic copy (no enumeration oracle). Proven by `TestErrorHeadlinesAreHuman` (U21) and I15's injected-description test. |
| **C26** | **I12/I15's *"303 … `Location`"* was wrong: both branches RENDER a page whose href is the destination** (test-plan correction) | §10's shapes table puts `Return to {DisplayName}` *inside* the ATTRIBUTABLE render list, the block says *"the button can only render behind a crafted URL"*, C8/Q6 call it rendered, and `021c:297` draws it while `:324` names it a *"`Return to…` link (`a-link`)"* — a server 303 would bypass the whole Title/Body/details/help render §10 exists to specify. Corrected at §10's shapes line and §11's `Cancel` (`303 …` → the control's href), I12 rewritten (400 page whose `Return to …` href **is** the exact stored URI + `error` + `state`; non-registered ⇒ same 400 unattributable with **no** link), and I15 gains the pinned statuses (gate 302 code-only `Location`, A16 401, injected 400). Cited at `errorpage_integration_test.go:23`. |
| **C27** | **I5's audit action was `authn.session.grant_revoked`; the authoritative name is `authn.grant.revoked`** (test-plan correction) | The draft's name appears nowhere else: the writer is `grants.go:96`, and both the catalog (`023`, `023a`, `025b`, `modules/authn/README.md`) and M2.2's own `store_integration_test.go:604` assert `authn.grant.revoked`. Corrected at §7 and I5; the test asserts the real name (`account_sessions_integration_test.go:250`). |
| **C28** | **§3 placed the integration tests in `modules/authn/internal/flows/`; they are `cmd/asmita`'s** (test-plan correction) | These rows drive the full HTTP stack (`newOIDCEnvOpts` + gateway + DSN trio), which only `cmd/asmita` has — `modules/authn`'s own integration tests use the DSN directly and cannot serve them. Built: `cmd/asmita/{account_sessions,account_danger,errorpage}_integration_test.go` (same base names) + I17 in the pre-existing `cmd/asmita/account_mfa_integration_test.go`. §3's U-row names `logout_extended_test.go`/`session_expired_test.go` were never created either: A14's units live in `account_logout_test.go`, A16's in `errorpage_test.go`, U25's in `account_totp_gate_test.go`. §3 corrected. |
| **C29** | **I13 said *"200"*; A16 answers 401** (test-plan correction) | §10's status mapping is `login_required` ⇒ 401 and *"A15 never answers 200"* — A16 renders on that same `handleError` path, so a live-row render is 401 like every other A16 render. Corrected at I13; the test asserts 401 for both live and consumed rows (`errorpage_integration_test.go:71`, which cites this row). |
| **C30** | **I5's account session must be created BEFORE the exchange** (build fix) | `accountSession` first: the exchange writes the grant (`linkGrant`), and once it exists `GrantCovers` skips consent — a sign-in driven after it would never reach the consent landing, so the cookie could not be obtained (`account_sessions_integration_test.go:210-213` comment). |
| **C31** | **I16's second env signs in as its own subject** (build fix) | `SeedSubject`'s **global** PK (`032ea`'s global user id) already belongs to the first env's live tenant and the fixture leaves it alone, so the constant seed has no credential under the second tenant and its sign-in fails. The `on` env seeds a fresh subject (`uuid.NewString()` + `EnsureSeedUser` + `seedSignInCredential`), the cross-subject pattern from I6 (`account_sessions_integration_test.go:350-361`). |
| **C32** | **`ListGrants` needs a LEFT JOIN + a `ClientName` fallback** (build fix) | §7 pins *"ClientName (fallback ClientID when the name is empty)"*. The read joins `authn.clients` with `COALESCE(display_name,'')` so a grant whose client row is gone still lists (`grants.go:30`), and the handler falls back to `ClientID` (`account_apps.go:64-67`); proven by `TestAppsNameFallsBackToClientID`. |
| **C33** | **I5's `Last used` assertion pins the label + non-em-dash** (build fix) | `linkGrant` writes `last_used_at=now()` (`grants.go:67-71`), so this cell carries a **date**; an em-dash assertion would be wrong here (the em dash is the nil-only case — U8's unit proof). I5 asserts `"Last used "` **and** `NotContains "Last used —"`, staying format-agnostic about which date layout renders. |
| **C34** | **Round 3 F1 — four pages shipped without the fixed help slot** (critic) | §6 step 5, §8 step 5 and §9's slot table all mandate the fixed help slot, and `022` C8 fixes its position on every self-service page (*"content varies, position does not"*). Added verbatim `Need help? Contact your admin` (the design's copy — `022b:248`/`:286` and `022c:82`/`:99` draw the same words) to `account-sessions.html` (after the two notes), `account-apps.html` (after the `Rows` `{{end}}`, so the empty state carries it too), `account-danger.html` (below the card) and `logout-confirm.html` (below `Cancel`); asserted in the four GET tests U26 names. |
| **C35** | **Round 3 F2 — the Current marker shipped as `&bull;`, not `●`** (critic) | §6 pins `This device ●` and `022b:240` draws the filled circle. Corrected in the template and all three assertion sites (`account_sessions_test.go`, `cmd/asmita/account_sessions_integration_test.go` ×3). |
| **C36** | **Round 3 F3 — A14's count line showed `033`'s single-device sentence for N=1** (critic) | §9's slot table pins the count copy for **every** N (*"(N=1 ⇒ 'You're signed in on 1 device.')"*) and scopes *"`033` behaviour, unchanged"* to the **primary button**, not the count; `033`'s own design never pinned the old sentence, and `021c:232` draws the count format. `logoutCount` now returns the singular for `len ≤ 1`, the plural for N≥2, and keeps `033`'s *"This will sign you out on this device only."* **only** as the seam-absent/read-fault fallback (§9's unchanged fault posture — no count is claimed that was not read). One closed-slice assertion updated: `session_bootstrap_integration_test.go:293` (N=1 now shows the count); `021c`'s A14 build note gets an addendum (§17). **Flagged at review as the one judgment call touching a `033` test.** |
| **C37** | **The live walk found D14's `?stepup=done` confirmation notice never rendering on any of this slice's three step-up-gated pages** (build fix, found by proof) | `dangerGET`, `renderSessions` and `renderApps` consumed `readStepUp` only for the **modal** (`stepUpModal`) and dropped the state's `Notice`, so a successful re-auth resumed to `?stepup=done` with neither modal nor notice — `033` D14 is normative (*"success ⇒ 303 `<resume>?stepup=done` ⇒ page shows a 'Confirmed — continue your action' notice"*), and password/identifiers/passkeys/backupcodes/authenticator all consume it. Fixed at the three render sites (`su := readStepUp(r)` → `page.StepUp = stepUp` → `if su.Notice != "" { page.Notice = su.Notice }`, the password-page pattern, `su` winning over a query notice as there). Regression: **U27**. Proven live — the walk's B10 ladder now shows `Confirmed. Continue your action.` after `POST /reauth` (`s4d-b10-done.html`). No test ever GET these three pages with `?stepup=done` before (§13 only tested the modal *triggers* U4/U9/U13), which is why both the unit and integration suites stayed green over the gap. |

## 16. Independent critic record

### Round 1 — self-grill (`design-grill` answers 1–17 + §2b probes), 2026-11-11

**Verdict: APPROVED WITH CHANGES — one P4 dead member removed, one P4 gap posed as §18 Q6; no open
BLOCKER.**

| Probe | Result | Finding |
| --- | --- | --- |
| **P1** tenancy/RLS execution trace | **PASS (by reference)** | §4.1 runs `Deactivate` *"under the caller's tenant context, sharing the `032ea` §5 `beginTx` spine"* — which opens `tenancy.Begin`. B8/B9 read through `contract.SessionReader`, already RLS-scoped since M2.2. No query on the bare pool. |
| **P2** branch equivalence (enumeration oracle) | **PASS** | Every surface here is authenticated as the subject: a non-owned `session_id` is a **404**, not a *"not yours"* (no cross-subject probe channel); `Deactivate` acts only on the session's own subject, so `ErrUserNotFound` is unreachable from outside; A15's unattributable mode drops `error_description` entirely, so an attacker cannot distinguish *"unknown client"* from *"bad redirect_uri"* — both render byte-identical generic copy. |
| **P3** error taxonomy | **PASS** | `ErrUserNotFound` → 404; A15's fixed title table with a generic fallback (unknown code ⇒ unattributable); A16 only ever fires on `login_required`. A15 never answers 200. |
| **P4** call-site & test-feasibility | **1 FIXED + 2 POSED** | **Fixed:** `Client.PostLogoutURIs` had no caller in this doc (only §18 Q1's *possible* seam) — **removed** from the A15 read model, returning only if Q1 approves. **Resolved §18 Q6 = A (2026-11-11):** A15's *attributable* branch is specified, unit-tested and **built** despite being unfed — nothing passes a live `authRequestID` to `/error` today, and the user chose wireframe fidelity over the smallest diff. **Deliberate, recorded:** `ActionAccountDelete` keeps a title with no caller (§15 C5), so the table is not reopened by a successor. |
| **P5** read/write validation symmetry | **PASS (n/a)** | This sub-design adds no validation seam; B8/B9/B10 read and mutate already-validated rows. |
| **P6** reconciliation sweep | **PASS, after repair** | C1–C9 recorded. Two repairs made this round: the index-Q4 citations were qualified as `` `032e` §8 Q4 `` so they cannot collide with this doc's local §18 Q4, and every line citation was re-verified against HEAD (`render.go:89-101`, `account.go:59-65`, `stepup.go:24`, `contract/session.go:28`, `account.go:28`). |

**Answers 1–17:** why-preamble present · options for every decision (E25–E32) · implementation-ready
(verbatim `ClientReader`, verbatim `Deactivate`, verbatim A15/A16 algorithms, **no migration**) ·
§18 open questions (Q1–Q6) · §10 verify record · §15 corrections · §17 same-change docs · **no new
Go dependency** · module boundary held (`directory/contract.UserWriter.Deactivate` is the only
cross-module write; sessions/grants stay behind `contract.SessionReader/Writer`).

### Round 2 — independent critic (`design-critic` agent), 2026-11-11

**Verdict: REWORK → all five findings for this doc applied; re-grill required on F3 only.**

| # | Sev | Finding | Disposition |
| --- | --- | --- | --- |
| **F3** | **MAJOR** | §4.2 said `ClientReader` is *"satisfied by `opstorage`"* while the interface returns `flows.Client` — but `flows` imports `opstorage` in four non-test files, so `opstorage` importing `flows` is an **import cycle and a build break**. Also, `clientColumns` (`opstorage/client.go:19-23`) does **not** select `display_name`, so the *"already loads"* claim oversold. | **Applied (§4.2 + C10).** The seam moved to **`modules/authn/contract`** (both packages already import it, so no cycle), and `opstorage` implements it with a **new narrow SELECT** (`client_id, display_name, redirect_uris`) instead of widening `clientColumns`, which the OP's own client loading depends on. `display_name` exists (`000009:36`) and `signin.go:88` already reads it. |
| **F5** | **MINOR** | *"118 `terminalError*` call sites"* is **108** at HEAD (96 + 12, non-test) — at four sites plus U21 — contradicting round 1's own claim that every citation was re-verified. | **Corrected at all five places** (C11); behaviour unaffected, but the round-1 claim is restated rather than quietly amended. |
| **F9** | **MINOR** | No `outbox.Subject*` pinned for `Deactivate`. | **Applied (§8 + C13):** `outbox.SubjectUserStatus` (`iam.v1.user.status_changed`), already in the M1.7 catalog — no new subject. |
| **F10** | **MINOR** | The `authn.account.deactivated` row was marked *"in-tx"* at a point where `Deactivate` had already committed and `GlobalRevoker` owns its own tx — **no open tx existed** for it to join. | **Applied (§8 + C12):** the row is dropped; directory's status-change audit rides **directory's** tx (`action="user.status_changed"`, `via:"self_service"`) and `023c`'s revocation audit rides authn's. Two modules, two rows, each in the tx that owns its write. |
| **F11** | **NIT** | `account.go:92-141` → `handleLogout` is `:99-144`; `opstorage/logout.go:143` is only the *comment* naming the engine's allow-list check (the validation runs in `zitadel/oidc`), so Q1's *"duplicate `:143`"* was wrong. | **Both corrected** (C14); §18 Q1 now says *"re-implement the engine-side check"*. |

**Probes after correction:** P1 PASS · P2 PASS · P3 PASS · P4 PASS (F3/F5 cleared; §18 Q6 now
answered **A** — built-but-unfed, stated in §10) · P5 PASS · P6 PASS.
**Probes after the §18 Q&A round:** all six probes re-run PASS — Q1/Q2/Q4/Q5/Q6 are resolved in
§18 and Q3's tightening (A′) is applied in §10/§11; no probe's finding is reopened.

### Round 3 — implementation critic (in-session), 2026-11-19

**Verdict: APPROVED WITH CHANGES — three findings (F1–F3 of *this* round; Round 2's F3/F5/F9–F11
keep their own numbering), all applied; no BLOCKER.** The `implementation-critic` subagent was
unavailable (provider usage limit), so the review ran **in-session**: cold read of every `032ed`
file against the wireframes and this doc's own text (same generator ≠ evaluator separation and
same fallback as `032ea`–`032ec`). Scope: the S4d diff only (§3/§12), per the milestone workflow.

| # | Sev | Finding | Disposition |
| --- | --- | --- | --- |
| **F1** | **MAJOR** | Four of the slice's own pages shipped **without the fixed help slot** that §6 step 5, §8 step 5 and §9's slot table mandate and that `022` C8 fixes in position on every self-service page: `account-sessions.html`, `account-apps.html`, `account-danger.html`, `logout-confirm.html`. | **Applied (C34 + U26).** Verbatim `Need help? Contact your admin` added to all four (B9's after the `Rows` `{{end}}`, so the empty state carries it too), asserted in the four GET tests U26 names. |
| **F2** | **MINOR** | The Current marker shipped as `This device &bull;` (an HTML entity) while §6 pins `This device ●` and `022b:240` draws the filled circle. | **Applied (C35).** Template + all three assertion sites now `●`. |
| **F3** | **MAJOR** | A14's count line showed `033`'s *"This will sign you out on this device only."* for N=1, contradicting §9's explicit *"(N=1 ⇒ 'You're signed in on 1 device.')"*; no row recorded the choice. | **Applied design-literal (C36).** N=1 ⇒ the singular count; `033`'s sentence survives **only** as the seam-absent/read-fault fallback (§9's unchanged fault posture); one closed-slice assertion updated (`session_bootstrap_integration_test.go:293`) and `021c`'s A14 build note amended (§17). **Flagged at review as the one judgment call touching a `033` test** — surfaced to the user at close. |

**Files reviewed cold, no finding beyond F1–F3:** `flows/{interfaces,account,account_sessions,
account_apps,account_logout,account_danger,errorpage,stepup,render}.go` + their `*_test.go` ·
`session/{store,grants}.go` · `contract/{session,client}.go` · `opstorage/{client,errorpage}.go` ·
`directory/contract/userwriter.go` + `internal/users/service.go` ·
`libs/ui/templates/pages/{account-sessions,account-apps,account-danger,logout-confirm,
session-expired,error}.html` · `cmd/asmita/{account_sessions,account_danger,errorpage}_integration_
test.go` + `account_mfa_integration_test.go`. Specifically verified sound: the four §4.2 seams and
their nil-deny-closed guards · `store.go`'s active-only comment already citing C16 · §4.1's
idempotency matching `users/service.go:344-360` (row-count visible; absent/deleted ⇒
`ErrUserNotFound`, never a successful deactivation) · the exact-match helper shared by A15's
`Return to …` and A16's `Cancel` · the hand-written B8 table's a11y parity with `a-table`
(`a-table-wrap`/`role="region"`/`tabindex`/`caption`/`th scope`) · `navCurrent`'s
`error`/`session-expired` → `/login` mapping keeping the shell's "Back to sign-in" dead-link-free ·
B10's status-before-containment ordering.

**Audit-name verification:** `authn.grant.revoked` is the only name in the tree — written by
`grants.go:96`, asserted by M2.2's own `store_integration_test.go:604` and this slice's I5, and
catalogued in `023`, `023a`, `025b` and `modules/authn/README.md`; the draft's
`authn.session.grant_revoked` appears nowhere in code or catalog (C27).

**Noted, not fixed (out of this slice's scope):**
- `signed-out.html` (033's signed-out render, the A14 no-session branch) carries no `<h1>` — U16
  preserves that branch byte-for-byte, so it is recorded as a `033`-surface observation, not an
  S4d fix.
- B1–B5 (`032ec`) still render no help line — a cross-slice gap; this slice fixed only its own
  four pages. Carried forward as a note, not silently widened here.

## 17. Same-change docs

- `modules/authn/README.md` — `/account/{sessions,apps,danger}`, A14's three actions, A15/A16,
  `ActionSessionsRevokeAll`, the four new titles, the final nav order.
- `modules/directory/README.md` — `UserWriter.Deactivate`.
- `022c` §B10 — deviation note for C1 (Deactivate only in v1).
- `021c` §A14/§A15/§A16 — build notes for the three actions, the two error modes and the A16
  template, mirroring `033`'s existing A13/A14-lite notes, **plus the two deviations**: A15's
  attributable branch is **built but reachable only by a crafted URL** (C8, §18 Q6 = A) and A16
  renders from `/error` rather than `/login` (C9). Also record **§18 Q3 = A′**: A15's
  `[ Return to … ]` slot renders as drawn, but its href carries `error` + `state` and **not**
  `error_description`.
- `032c` §8 Q7 #4 — **reopened narrowly** by A15's `Return to …` and A16's `Cancel` (§15 C2,
  §18 Q3 = A′): the destination comes from the stored row and is exact-matched against the
  registered `redirect_uris`, never from a query. Every other error path keeps
  `terminalErrorNoExit`, so the rule itself is unchanged — one note in §8 Q7 pointing here is
  enough; `032c`'s own answer stands for every other branch.
- `032ec` §14 C4 — **resolved**: `ActionTOTPSetup` is gated in `032ed` §12 (§18 Q5 = A), so the
  row's *"handed to `032ed` §18 Q5"* now names an outcome rather than an open question.
- `033` §5.7 (`stepUpTitles` + `stepup.go`) — append the `ActionTOTPSetup` row that `033`
  explicitly delegated (*"`032e` appends rows for the actions it wires"*), and note that
  `authenticatorVerifyPOST` now carries the gate its sibling already had.
- `022b` §B8 — **build note, not a deviation** (§18 Q4 = A): the *"tenant policy can disable"*
  slot is satisfied by the existing **`authn.session.location.enabled`** (default `true`, read in
  `session.Store.List`, inherited from `023a`); name the key so a reader knows which policy the
  drawing refers to. **C6 is retracted** — nothing was deferred. 
- `033` §5.5 / §7.2 L2 — mark the session-count summary, the two extra logout actions and the
  latency honesty as delivered; L2's interstitial recorded as pending Q1.
- `spec.md` §5.1 — `B-sessions`/`B-apps` move to demonstrated; `B-danger` stays unmet (`032e` Q4).
- HTML companion: `032ed-sessions-danger.html`.

---

## 18. Open questions for the user at review

| # | Question | Recommended | Source |
| --- | --- | --- | --- |
| **Q1** ✅ **answered 2026-11-11** | Should the **RP-initiated logout interstitial** (`033` §7.2 L2, `021c` §A14) be built in this sub-design, or deferred? Building it means `flows` handles `/end_session` — either reusing `opstorage`'s existing post-logout allow-list check through a new `ClientReader`-style seam, or duplicating that rule (an open-redirect control in two places). | **A — deferred to its own slice.** The deferral costs **hygiene, not security**: `zitadel/oidc` terminates the session server-side in `TerminateSessionFromRequest`, so the leftover cookie points at a session that is already gone and is rejected on the next request (`033` D19: *"stale cookies are denied server-side"*) — swept at the next `/logout`. The three escalating actions are the actual security payload and ship now. The cost of *building* it is worse: the allow-list validation lives inside `zitadel/oidc` (our `logout.go:140-143` holds only the comment naming it), so `flows` would have to duplicate an open-redirect control or take a new seam *plus* intercept an endpoint the engine already mounts. **If it is ever built, the only safe shape is seam reuse — never a second implementation of the allow-list.** Carried to the index *Out of scope* table so it is never mistaken for a shipped control. | E29 · `033` L2 · `021c` A14 · `logout.go:140-143` |
| **Q2** ✅ **answered 2026-11-11** | After **Deactivate**, is a **self-restore** path in scope? The `022c` copy says *"You can re-enable later"*, but a deactivated user cannot sign in, so today only an admin (M5.1) can re-enable them. | **A — no self-restore in v1** *(user choice, matching the recommendation)*. The `022c` copy is corrected in place rather than abandoned: §8 ships *"Temporarily disable sign-in. An administrator can re-enable you."*, so the page promises nothing the reader cannot act on. Three reasons, each from the codebase: **(1)** self-restore needs an authentication path for an account whose sign-in was just revoked — which is exactly what Deactivate removes — so it is a design problem (what does the user prove identity *with*?), not a rendering one; **(2)** an emailed reactivation link would have to trust a `verified=false` identifier (D-E5) to **resurrect a deliberately disabled** account — a harder risk class than `032eb` §9 Q2's recovery mail, where the mailbox *is* the factor; **(3)** admin re-enable already has a surface (M5.1) and research Q4 already scoped B10 to Deactivate only (`Delete`/`restore_until`/purge deferred), so the reverse direction is the same scoping call. Keeps `032ed` migration-free and inside E28/A. **B rejected** — a new token purpose, endpoint, email type and limiter mid-slice, reopening a trust question harder than the one just answered. **C rejected** — it withholds the one useful instruction (find an admin) and amends `022c:74`/`:111` more aggressively than A. `022c` N7's self-restore interstitial stays deferred with the rest of the lifecycle (`032e` §8 Q4). | E28 · `022c` N7 · `032e` §8 Q4 · D-E5 |
| **Q3** ✅ **answered 2026-11-11** | **A15's `Return to …` button** reopens `032c` §8 Q7 #4 (no exit link on `/error`) for this one branch (E30/A). Confirm? | **A′ — render the button, but the outbound URL never carries `error_description`.** The id is loaded and checked live, and the destination is an **exact** member of the client's registered `redirect_uris` taken from the **stored row**, so `032c` Q7 #4's stated objection (*"any authRequestID in the query is untrusted here"*) does not apply *to this branch*; every other error path keeps `terminalErrorNoExit`. **The tightening the user asked for:** §10's draft wrote `?error=<code>&error_description=<desc>` with `desc` read straight from the query — the only caller-controlled string in the outbound URL, and the one way a crafted link could put attacker prose onto a **real RP's** callback (the only way the button ever renders is a crafted URL carrying a live id — see Q6). A′ forwards `error=<known code>` (the render already requires a known code: an unknown one falls to unattributable, so this is a fixed RFC 6749 enum) **plus `state=<row.state>`** so the RP can correlate — both from the stored row — and **drops `error_description` entirely**. The RFC's own reading supports it: §10 quotes §4.1.2.1, *"`error_description` is for the client developer, not the end user"* — the same reason A16's gates drop `error_description=Sign in first.`. Same rule applied to **A16's `Cancel`** (§11), which builds the identical outbound redirect. | E30 · §15 C2 · `021c` A15 · `op/error.go:86` |
| **Q4** ✅ **answered 2026-11-11 (corrected mid-question)** | **E25's location policy key** — originally framed as *"deferring `022b` §B8 Q5's 'tenant policy can disable' to keep one-consumer config out of this slice"*. The user first chose **B (build it now)**; specifying that revealed the premise was wrong, and on the corrected record the user chose **A**. | **A — correct the record; build nothing.** The key already exists and is already wired: `authn.session.location.enabled` at `token/policy.go:44`, registered at `:177` with `Default: true`, **read** at `session/store.go:604`/`:646` (which is `023a:501`'s spec verbatim) and **integration-tested** at `store_integration_test.go:302-315`; the store reaches it through `session.New`'s `cfg` (`authn.go:120` passes `nil` ⇒ `effectiveFromContext`, `store.go:69-73`), so the request-scoped `Effective` from G1's middleware is what `ListSessions` sees. This was already decided in **M2.2** — `023` §8 Q4 (*"tenant toggle (`authn.session.location.enabled`)"*) and the key table at `023:200`. Consequently **E25/A's stated cost is struck** (*"register it later, one line at the render site"* — there is nothing to register and the gate belongs in the read model), **E25/B is rejected as a duplicate authority** (a second key for a concept `023:200` owns, with `store.go` already reading the first), and **C6 is retracted** — nothing was deferred, so `022b` §B8 carries a **build note** rather than a deviation. What `032ed` actually owns is only the render half `U2`/`U2a` covers (`nil ⇒ "Unknown"`, source note kept as `022b:233` draws it) plus **I16**, the one link no unit test covers: that `flows` passes the request `Effective` down into `ListSessions`. | E25 · §15 C6 · `022b` §B8 Q5 · `023` §8 Q4 · `023:200` · `store.go:604` · `store_integration_test.go:302` |
| **Q5** ✅ **answered 2026-11-11** | **`ActionTOTPSetup` is ungated.** It sits in `DefaultStepUpChecker`'s switch (`stepup.go:60`) but has **no `stepUpTitles` row and no caller**, so `authenticatorVerifyPOST` — the POST that *completes* TOTP enrolment at `/account/authenticator` — runs with no step-up, while its sibling `remove` is gated (`account_authenticator.go:188`). `032ec` §14 C4 recorded the gap rather than patching it (B6 is outside B1–B5). Fix it in `032ed` §12? | **A — gate it** *(user choice, matching the recommendation)*: add `ActionTOTPSetup: "before adding your authenticator app"` to `stepUpTitles` **and** a `StepUp.Check(ActionTOTPSetup)` block in `authenticatorVerifyPOST` mirroring `authenticatorRemovePOST`'s (`account_authenticator.go:188-196`) — `err != nil` ⇒ log + 500, `need` ⇒ 303 `?stepup=totp_setup`, else `ConfirmEnrolment`. **Both halves are load-bearing:** `stepup.go:108` drops any action whose title row is empty, so a check without the title redirects and renders nothing — a loop; the constant (`:21`) and switch row (`:59-62`) already exist, so no new mechanism is introduced. *Why it matters:* the **escalating** action (bind a factor you control) was unguarded while the **reducing** one was guarded — the wrong way round for `021c` §A13. **Cost corrected during the question:** the draft claimed existing enrolment tests would need rewriting — **wrong**. `account_mfa_integration_test.go:61` runs on a session seconds old (`accountSession` → `driveSignIn`) and `stepUpFreshness` is 5 min (`033` D12) ⇒ `Check` false ⇒ untouched; `session_bootstrap_integration_test.go:393` asserts 403 from `sameOrigin`, which runs **before** the gate (`handleAuthenticator`) ⇒ never reaches it; `account_stepup_test.go:255` posts `remove`. **One new test only** (§13 U25/I17). Touches one `033`-owned file, which `033` §5.7 itself delegated (`032e appends rows for the actions it wires`). | `032ec` §14 C4 · `033` §5.7 · `021c` A13 · `stepup.go:108` · `account_authenticator.go:188` |
| **Q6** ✅ **answered 2026-11-11** | **Build A15's *attributable* branch even though nothing feeds it in v1?** Nothing passes a live `authRequestID` to `/error` today — the engine has no error endpoint configured, and both of our own gates send only `error=login_required`, which A16 owns. So every v1 request renders the **unattributable** branch (generic headline, help slot, no outbound link). | **A — build it** *(user choice)*. Cost accepted as deliberate rather than accidental: `contract.ClientReader` ships as a real seam with a real narrow `SELECT (client_id, display_name, redirect_uris)` and real tests, and the branch renders correctly whenever a live id reaches `/error`. **The draft's stated rationale was wrong and is corrected here:** it claimed the branch is *"what the OIDC error redirect will need the moment one is wired"* — but `zitadel/oidc`'s `TryErrorRedirect` (`pkg/op/error.go:86`) builds the URL from `authReq.GetRedirectURI()` and goes **straight to the RP**, or returns a `400` from the engine when it cannot; `provider.go:43-52` configures no error endpoint. So there is no known future feeder, and the honest justification is **wireframe fidelity** (`021c` §A15 draws two modes), not engine plumbing — recorded so nobody later cites the disproved reason. The **unfed** status is stated openly in §10 and §15 C8 rather than hidden, and the same "built-but-unfed" call covers **§11's live-id branch** (`Sign in and continue` / `Cancel`), which likewise needs a crafted URL because neither gate carries `authRequestID`. | §10 · §15 C8 · `021c` A15 · `op/error.go:86` |

**Review outcome: S4d `APPROVED` by the user 2026-11-19.** The package was presented with two flags — **F3/C36** (the N=1 singular count line, the one judgment call, touching a closed `033` test at `session_bootstrap_integration_test.go:293`) and **C37** (the live-walk-found D14 notice gap on all three step-up-gated pages, fixed + U27). **F3 accepted as-is** (§9 pins the count for every N; `033` never pinned the old sentence; the walk proves the singular live). Verify records: §14 — `make check` exit 0 · `make test-integration` exit 0 · `make docs-links` exit 0 (484 links) · walk `.tmp/walk-032ed.log`. Fixture hygiene: tenant `walk`'s signing key had been sealed under a different master than `.tmp/walk.env` (proved by a throwaway probe, deleted) — rotated with `asmita rotate-signing-key -tenant walk -force`.
