# 022c — Danger zone wireframes (UX.3, page B10)

> **Status**: `APPROVED` (user approved 2026-10-20). Wireframe drawn (B10); grilled (r1–r10, §8 of parent); Q1 grace/restore flow applied 2026-10-20.
> **Parent**: [`022-auth-self-service-wireframes.md`](022-auth-self-service-wireframes.md) — read
> §3–§7 first (the account-center model, render contract, state triad, step-up, confirmations and
> standards all live there).
> **Pages**: B10 · **Feeds**: `M1.2` (lifecycle status transitions + grace/restore slice), `M2.5` (surface), `D017`/`M3.2`
> (step-up + grace policy), `M1.7` (audit/outbox in-tx on the transition).
> **Research**: `R` §8 (danger zone & account lifecycle).

Drawn **inside the account shell** (`020c` §3.3) as a **visually separated** zone — the danger zone is
the last nav item and its content is separated from the rest (`019` §3.2; `020b` danger button).

---

## 0. Why we're building this

### Problem statement

The danger zone (B10) — deactivate / delete the account — has no wireframe. It is the most
consequential irreversible action in the product, and the one WCAG 2.2 SC 3.3.4 (Error Prevention,
Legal/Financial/Data) and every vendor norm (`R` §8) require to be a **confirmation ladder**, not a
bare "Are you sure?". Asmita implements both actions as **`M1.2` lifecycle status transitions**
(auditable via `M1.7` in-tx): **deactivate → `disabled`** (reversible), **delete → a deletion request
that enters a timed grace window** (`restore_until`) **before purge**. In v1 the grace/restore flow
**is rendered** (user decision 2026-10-20, superseding the earlier F13/N3 deferral): B10 shows the
`restore_until` date and a **restore** action, and the deletion-request status plus the grace columns
are recorded as **prerequisites** on `M1.2` + `D017`/G1 (§"Design decisions"). Without a design, the
destructive default, the typed-confirmation phrase and the grace semantics are improvised.

### Value

Fixing the danger-zone interaction once — a **separated zone**, **deactivate (calm, reversible) vs
delete (reversible-within-grace, then purge)**, and a **confirmation ladder** (consequences → step-up →
typed phrase → destructive button not default focus) — lets `M2.5`+`M1.2` build against a
reviewed contract and bakes in the error-prevention requirement that is the hardest to satisfy after
the fact. Rendering the **restore-until** date and **restore** action in v1 gives users a real
recovery window instead of an irreversible tombstone — the safety property every researched console
offers (`R` §8).

### Criticality & priority

*Product*, part of `UX.3`, **now** — the design gate for the account-center lifecycle surface. Blast
radius if wrong: an accidental irreversible deletion is a **data-loss and compliance defect** (WCAG
3.3.4; GDPR), and a destructive action without step-up is a session-riding attack surface. **Task id +
Depends → Done when:** `UX.3` · `UX.0`, `UX.1` → *wireframes approved; feeds 2.5*. Design-only;
parallel-safe with `UX.2`/`UX.4`/`UX.5`.

---

## B10 — Danger zone (deactivate / delete account)

`GET/POST /t/{tenant}/account/danger` · owner `M1.2` lifecycle + `M2.5` · `019` §5.1 B10

**Purpose.** The separated destructive zone: a **calm deactivate** (reversible status transition, re-enable later) and a
**delete** (a deletion request that enters a **timed grace window**, `restore_until`, then purges) — each behind a confirmation ladder (§6.2, `a-confirm-dialog`) with a prominent Cancel distinct from
close (research §8). Step-up required for both actions (fresh-step-up carrier, F7). The **grace-period → restore-until → purge** flow **is rendered in v1** (user decision 2026-10-20, superseding F13/N3): B10 shows the `restore_until` date and a **restore** action, and the deletion-request status + grace columns are recorded as `M1.2`+`D017` **prerequisites** (§"Design decisions").

**Slots.** `Title` "Danger zone" · zone intro (visually separated) · **Deactivate** action (step-up, confirmation via `a-confirm-dialog`, consequence copy) · **Delete account** action (confirmation ladder: consequences → step-up → **type-to-confirm** the account identifier → destructive button not default focus, `a-confirm-dialog`) · **`restore_until` / grace-period display** (v1; shown once a deletion is requested) · **Restore** action (v1; only when a deletion is pending or the account is disabled) · export-before-delete affordance when the product supports it · submit button disabled during submit (value-bearing inputs stay enabled/serialize, F19); `LiveRegion` announces progress. Consumer-defined interface `SelfServiceLifecycle` referenced at design level (N2).

**Wireframe**

```
+------------------------------------------------------------------------+
| ◧ Acme IAM                                    alice ▾      Sign out     |
+----------------------+-------------------------------------------------+
| Overview             |  Danger zone                                     |  ← <h1>
| Profile              |  ─────────────────────────────────────────────   |
| Password             |  ! These actions affect your whole account.       |  ← a-alert warning
| Identifiers          |    They are audited. Deactivate is reversible;    |     (visually separated zone)
| Passkeys             |    delete starts a grace period you can cancel.   |
| Authenticator app    |  +-- Deactivate account ---------------------+  |
| Backup codes         |  | Temporarily disable sign-in. You can        |  |
| Sessions             |  | re-enable later.                            |  |
| Connected apps       |  |                        [ Deactivate ]       |  |
|                      |  +-------------------------------------------+  |
|  ! Danger zone (here)|  +-- Delete account ------------------------+  |
|                      |  | Delete your account. You have a grace       |  |
|                      |  | period to restore it before it is purged.   |  |
|                      |  |                            [ Delete ]       |  |
|                      |  +-------------------------------------------+  |
|                      |   Need help?  Contact your admin                 |
+----------------------+-------------------------------------------------+
```

When a deletion is pending, the zone replaces the two actions with the **pending state** — the
`restore_until` date and a **Restore** action:

```
+------------------------------------------------------------------------+
| ◧ Acme IAM                                    alice ▾      Sign out     |
+----------------------+-------------------------------------------------+
| Overview             |  Danger zone                                     |
| ...                  |  ─────────────────────────────────────────────   |
|  ! Danger zone (here)|  ! Your account is scheduled for deletion.        |  ← a-alert danger
|                      |    It will be permanently purged on              |
|                      |    2026-11-03 (in 14 days).                      |  ← restore_until
|                      |    [ Restore account ]                           |  ← restores; step-up
|                      |   Need help?  Contact your admin                 |
+----------------------+-------------------------------------------------+
```

Both actions open the shared **`a-confirm-dialog`** (Cancel = initial focus). **Deactivate** is a
two-step confirmation; **Delete** is a three-step ladder ending in a typed phrase:

```
   Deactivate (stages: consequences → step-up → confirm)
   +---------------------------+     +---------------------------+
   | Deactivate your account   | →   | Confirm it's you          |
   | - you'll be signed out    |     | (passkey / authenticator) |
   | - re-enable later         |     |   [ Cancel ] [ Continue ] |
   | [ Cancel ] [ Deactivate ] |     +---------------------------+
   +---------------------------+                ↓
                                    +---------------------------+
                                    | Deactivate your account   |  ← final confirm
                                    |   [ Cancel ] [ Deactivate ] |     (not default focus)
                                    +---------------------------+
```

```
   Delete (stages: consequences → step-up → type-to-confirm, destructive variant)
   +-------------------------------+     +---------------------------+
   | Delete your account           | →   | Confirm it's you          |
   | - starts a 14-day grace       |     | (passkey / authenticator) |
   |   period (restore until       |     |   [ Cancel ] [ Continue ] |
   |   2026-11-03)                 |     +---------------------------+
   | - purged after the grace      |                ↓
   |   period; not before          |     +---------------------------+
   | [ Cancel ] [ Continue ]       |     | Type "alice" to confirm:  |
   +-------------------------------+     | [ ______________ ]        |
                                          |   [ Cancel ] [ Delete ]   |  ← not default focus
                                          +---------------------------+
```

The **Delete** ladder's step-1 consequences state the grace period and the purge date; **Deactivate**
has no typed-confirm step (it is reversible by re-enabling).

**Slots.** zone intro (`a-alert variant=warning`, visually separated) · **Deactivate** (step-up + `a-confirm-dialog`; maps to `status='disabled'`) · **Delete** (ladder: consequences → step-up → **type-to-confirm** the account identifier → destructive button not default focus; maps to a **deletion-request status entering the grace window**, `restore_until`) · **pending state** (replaces the actions when a deletion is pending: `restore_until` date + **Restore** action, step-up gated) · `SelfServiceLifecycle` (consumer-defined, design-level, N2) · `LiveRegion`.

**States (V2).** loading = submit busy. empty = n/a. error = step-up failure copy; failed transition leaves account in safe state (deny-closed I4), never half-deletes.

**Design decisions (Q1=B, 2026-10-20 — supersedes F13/N3).**

- **Lifecycle mapping (v1, grace/restore rendered).** Current `M1.2` status CHECK is `('active','disabled','deleted')` (migration `000002`, 009 §3) with no grace columns, and `D017` has no grace keys yet. Per the user decision (2026-10-20), UX.3 v1 **renders the grace/restore flow** and records the required data as **prerequisites** (below), rather than deferring the flow. v1 mapping: **Deactivate → `status='disabled'`** (reversible) and **Delete → a deletion-request state with `restore_until`**, from which the user can **Restore** (back to `active`) within the window; when the window elapses the account is **purged** (`deleted`). B10 shows the `restore_until` date and the **Restore** action in v1.
- **Prerequisites (must land before `M2.5` builds B10).**
  1. **`M1.2` schema slice** — add a lifecycle state for a **pending deletion** (e.g. a `deletion_requested` status or an equivalent flag) plus a **`restore_until`** timestamp column (and any `deleted_at`/purge marker the purge job needs); migration follows `M1.2`'s idempotent, up/down/up-proven convention.
  2. **`D017`/G1 grace config key** — register the **grace length** (safe default, e.g. 14 days) in the tenant config registry (`00-global/017`, G1), **fail-closed to the default when unset**.
  3. **Purge job** — a scheduled/system-batch job that purges accounts whose `restore_until` has elapsed (recorded here as a dependency, owned by `M1.2`/G1, not drawn in this wireframe).
  These are **recorded dependencies**, not fabricated here; the wireframe binds to their contract (a `restore_until` value and a restore transition) and never invents keys or columns.
- **Lifecycle transition, not row-drop** — destructive actions write a status change; audit and outbox rows are written **in the same tx** (`M1.7`), so actions are auditable. **Deactivate is reversible** (re-enable); **delete is reversible within the grace window** (`restore_until`), and becomes irreversible only when the purge job runs at window end.
- **Restore entry point (N7, now in v1).** When an account is disabled or has a pending deletion, the account interstitial / sign-in path surfaces the **restore** path, and B10 renders the pending state with the `restore_until` date and the **Restore** action. Restore is **step-up gated** (F7) and writes an audited in-tx transition back to `active`.
- **No dark patterns** — Cancel prominent, specific labels, destructive button never default focus, type-to-confirm for delete.
- **Built v1 deviation (`032ed` C1, `032e` §8 Q4 = D, 2026-11-19) — Deactivate only.** `M2.5`
  (`032ed` §8/§12) ships **`Deactivate`** behind the ladder (confirm → step-up → audited
  `status='disabled'` in one tx with outbox + audit, `GlobalRevoker` containment after the status
  change; copy *"Temporarily disable sign-in. An administrator can re-enable you."* — `032ed`
  §18 Q2 = A, no self-restore). **`Delete account`, the `restore_until` grace display and `Restore`
  are NOT rendered** — they stay blocked on the three prerequisites above (`M1.2` pending-deletion +
  `restore_until`, `D017` grace key, purge job), and the sign-in-path restore interstitial (N7) is
  deferred with them. The wireframe keeps drawing them (UX.3 Q1, 2026-10-20); v1 simply never
  presents a button it cannot honour — `spec.md` §5.1 `B-danger` therefore stays **unmet** until
  those land.

---

## B10 cross-checks

| Check | B10 |
| --- | :-: |
| V1 wireframe drawn (boxed, named slots) | ✓ |
| V2a loading + error state drawn | ✓ |
| V2b empty state drawn *where reachable* (§5.2) | n/a |
| V3 only `020b` §3 components or §9.2 amendments (`a-confirm-dialog`) | ✓ |
| V4 `§5.3` error taxonomy | ✓ |
| V5 A13 step-up trigger + return | **✓** (deactivate + delete + restore) |
| V6 verify-before-change pending state | n/a |
| V7 confirmation ladder; Cancel prominent; destructive not default focus | **✓** |
| V8 nav matches `019` §5.3; `aria-current` (Danger zone = last item) | ✓ |
| V9 help slot fixed position | ✓ |
| V10 tokens only, no custom CSS on security controls | ✓ |

---

## 11. Approval record

| Round | Who | Verdict | Date |
| --- | --- | --- | --- |
| Self-grill + independent `design-critic` | agent | findings applied (parent `022` §8) | 2026-10-17 → 2026-10-20 |
| User review (Status → `APPROVED`) | **user** | **APPROVED** — Q1 grace/restore flow applied to md + HTML companions | 2026-10-20 |
