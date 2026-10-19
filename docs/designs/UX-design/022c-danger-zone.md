# 022c — Danger zone wireframes (UX.3, page B10)

> **Status**: `DRAFT` (2026-10-17 — UX.3). Wireframe drawn (B10); grilled (r1–r10, §8 of parent); pending user approval.
> **Parent**: [`022-auth-self-service-wireframes.md`](022-auth-self-service-wireframes.md) — read
> §3–§7 first (the account-center model, render contract, state triad, step-up, confirmations and
> standards all live there).
> **Pages**: B10 · **Feeds**: `M1.2` (lifecycle status transitions), `M2.5` (surface), `D017`/`M3.2`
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
(auditable via `M1.7` in-tx): **deactivate → `disabled`** (reversible), **delete → `deleted`**
(immediate tombstone). A timed **grace-period → purge / restore-until** flow is **deferred to `D017`/`M1.2`
(G1)** and **not rendered in v1** (see §"Design decisions"). Without a design, the destructive default,
the typed-confirmation phrase and the (deferred) grace semantics are improvised.

### Value

Fixing the danger-zone interaction once — a **separated zone**, **deactivate (calm, reversible) vs
delete (irreversible tombstone in v1)**, and a **confirmation ladder** (consequences → step-up → typed
phrase → destructive button not default focus) — lets `M2.5`+`M1.2` build against a
reviewed contract and bakes in the error-prevention requirement that is the hardest to satisfy after
the fact. (The visible **restore-until** date and grace window arrive with the deferred `D017`/`M1.2`
grace flow, G1.)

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
**delete** (lifecycle transition to a `deleted` tombstone) — each behind a confirmation ladder (§6.2, `a-confirm-dialog`) with a prominent Cancel distinct from
close (research §8). Step-up required for both actions (fresh-step-up carrier, F7). A timed **grace-period → purge** flow is **deferred** to a later `D017`/`M1.2` change (N3) and is **not** rendered in v1 (no `restore_until` UI).

**Slots.** `Title` "Danger zone" · zone intro (visually separated) · **Deactivate** action (step-up, confirmation via `a-confirm-dialog`, consequence copy) · **Delete account** action (confirmation ladder: consequences → step-up → **type-to-confirm** the account identifier → destructive button not default focus, `a-confirm-dialog`) · `restore-until` / grace-period display **only when grace columns exist** (post-G1; **never in v1**) · export-before-delete affordance when the product supports it · restore entry point exposed if account is disabled/in grace window (N7). Submit button disabled during submit (value-bearing inputs stay enabled/serialize, F19); `LiveRegion` announces progress. Consumer-defined interface `SelfServiceLifecycle` referenced at design level (N2).

**Wireframe**

```
+------------------------------------------------------------------------+
| ◧ Acme IAM                                    alice ▾      Sign out     |
+----------------------+-------------------------------------------------+
| Overview             |  Danger zone                                     |  ← <h1>
| Profile              |  ─────────────────────────────────────────────   |
| Password             |  ! These actions affect your whole account.       |  ← a-alert warning
| Identifiers          |    They are audited. Deactivate is reversible;    |     (visually separated zone)
| Passkeys             |    delete is not.                                |
| Authenticator app    |  +-- Deactivate account ---------------------+  |
| Backup codes         |  | Temporarily disable sign-in. You can        |  |
| Sessions             |  | re-enable later.                            |  |
| Connected apps       |  |                        [ Deactivate ]       |  |
|                      |  +-------------------------------------------+  |
|  ! Danger zone (here)|  +-- Delete account ------------------------+  |
|                      |  | Delete your account. This cannot be undone.|  |
|                      |  |                            [ Delete ]       |  |
|                      |  +-------------------------------------------+  |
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
   | - this cannot be undone       |     | (passkey / authenticator) |
   | - v1 marks the account deleted|     |   [ Cancel ] [ Continue ] |
   |   (data purge is deferred)    |     +---------------------------+
   | [ Cancel ] [ Continue ]       |                ↓
   +-------------------------------+     +---------------------------+
                                         | Type "alice" to confirm:  |
                                         | [ ______________ ]        |
                                         |   [ Cancel ] [ Delete ]   |  ← not default focus
                                         +---------------------------+
```

The **Delete** ladder's step-1 consequences state its irreversibility (and the v1 no-purge reality);
**Deactivate** has no typed-confirm step (it is reversible by re-enabling).

**Slots.** zone intro (`a-alert variant=warning`, visually separated) · **Deactivate** (step-up + `a-confirm-dialog`; **v1 maps to `status='disabled'`**) · **Delete** (ladder: consequences → step-up → **type-to-confirm** the account identifier → destructive button not default focus; **v1 maps to `status='deleted'` — a tombstone with no purge and no grace window**) · `restore-until` display when present · restore entry point when disabled/in grace window (N7) · `SelfServiceLifecycle` (consumer-defined, design-level, N2) · `LiveRegion`.

**States (V2).** loading = submit busy. empty = n/a. error = step-up failure copy; failed transition leaves account in safe state (deny-closed I4), never half-deletes.

**Design decisions (F13, N3).**

- **Lifecycle mapping (v1).** Current `M1.2` status CHECK is `('active','disabled','deleted')` (migration `000002`, 009 §3); no `pending_deletion`, `restore_until`, or dedicated grace columns/keys exist in D017 yet. Therefore in v1 the UI ships **two direct status transitions**: **Deactivate → `status='disabled'`** (reversible as supported) and **Delete → `status='deleted'`** (an immediate tombstone — the account row is marked deleted, with **no purge and no grace/restore window**). The **deletion request → grace period → purge** flow is **not implemented in UX.3 v1 UI**: D017/lifecycle keys do not exist yet, so v1 must **not** display a `restore_until`/grace UI it cannot honour. If a later `D017`/`M1.2` change adds grace columns, `restore_until` is displayed only then, and the restore path (N7) applies when disabled/in grace window.
- **Dependencies (G1).** Register lifecycle/grace keys in `D017` (`00-global/017`) and align any required `M1.2` schema changes before enabling the full grace/purge UI flow (fail-closed).
- **Lifecycle transition, not row-drop** — destructive actions write a status change; audit and outbox rows are written **in the same tx** (`M1.7`), so actions are auditable. In v1, **deactivate is reversible** (re-enable) and **delete is not** (immediate `deleted` tombstone); a reversible-within-grace delete arrives only with the deferred grace/purge flow (G1).
- **No dark patterns** — Cancel prominent, specific labels, destructive button never default focus, type-to-confirm for delete.

---

## B10 cross-checks

| Check | B10 |
| --- | :-: |
| V1 wireframe drawn (boxed, named slots) | ✓ |
| V2a loading + error state drawn | ✓ |
| V2b empty state drawn *where reachable* (§5.2) | n/a |
| V3 only `020b` §3 components or §9.2 amendments (`a-confirm-dialog`) | ✓ |
| V4 `§5.3` error taxonomy | ✓ |
| V5 A13 step-up trigger + return | **✓** (deactivate + delete) |
| V6 verify-before-change pending state | n/a |
| V7 confirmation ladder; Cancel prominent; destructive not default focus | **✓** |
| V8 nav matches `019` §5.3; `aria-current` (Danger zone = last item) | ✓ |
| V9 help slot fixed position | ✓ |
| V10 tokens only, no custom CSS on security controls | ✓ |
