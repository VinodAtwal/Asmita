# Axis 8 — Danger zone & account lifecycle / deletion (B10)

## Findings

The danger zone is the most strongly corroborated area across patterns, a11y standards, and vendor
practice. It has three converging rules.

### 1. Visually separate + label
The generic account-settings pattern calls for a **Danger Zone** section, visually separated from
normal settings, containing destructive actions
([UX Patterns — Account Settings](https://uxpatterns.dev/patterns/authentication/account-settings),
accessed 2026-10-17, confidence: Medium, tier: Established). This matches `019` §3.2
(*"clearly separated danger zone"*, internal Primary) and the base-components affordance in
`020b` (danger button variant).

### 2. Error prevention + explicit confirmation (WCAG normative)
WCAG 2.2 **SC 3.3.4 Error Prevention (Legal, Financial, Data)** — Level **AA** — requires that for
destructive submissions the action is **reversible, checked, or confirmed**
([WCAG 2.2 SC 3.3.4](https://www.w3.org/WAI/WCAG22/Understanding/error-prevention-legal-financial-data.html),
accessed 2026-10-17, confidence: High, tier: Primary). The understanding document's techniques are
directly adoptable: **G168** (request confirmation), **G155** (require a checkbox/confirm step),
**G99** (provide a way to recover) (same source). NN/g adds the interaction rules: confirm
**destructive** actions specifically, keep the confirm **near** the trigger, and include a clear
**Cancel** — the *"Cancel vs Close"* distinction (an X/close is not Cancel)
([NN/g — Confirmation dialogs](https://www.nngroup.com/articles/confirmation-dialog/) and
[NN/g — Cancel vs Close](https://www.nngroup.com/articles/cancel-vs-close/), accessed 2026-10-17,
confidence: High, tier: Established).

### 3. Grace period / reversibility (dominant vendor pattern)
The strongest evidence for account *deletion* is a **reversible grace period** rather than instant
hard-delete:

- **Atlassian** deletes accounts after a confirming dialog and places them in a **14-day grace
  period**, reversible, with a **deactivated** state before/at deletion
  ([Atlassian — Delete your account](https://support.atlassian.com/atlassian-account/docs/delete-your-atlassian-account/),
  accessed 2026-10-17, confidence: High, tier: Primary).
- **Okta** distinguishes **deactivate** from **delete**, with a **30-day** retention window before
  the account is permanently removed
  ([Okta — Deactivate/delete users](https://help.okta.com/en-us/content/topics/users-groups-profiles/usgp-deactivate-user-accounts.htm),
  accessed 2026-10-17, confidence: Medium, tier: Primary).
- **Bitwarden** requires the **master password** to confirm account deletion — a step-up binding,
  not just a checkbox ([Bitwarden — Delete your account](https://bitwarden.com/help/delete-your-account/),
  accessed 2026-10-17, confidence: Medium, tier: Primary).
- **Keycloak** gates *delete account* behind **entering credentials + confirmation**, and warns
  it is **irreversible** ([Keycloak — Account Console](https://www.keycloak.org/docs/latest/server_admin/index.html),
  accessed 2026-10-17, confidence: Medium, tier: Primary).
- The generic pattern also recommends typing a **confirm phrase** (e.g. the account email or
  "DELETE") and a **14–30 day grace period**
  ([UX Patterns — Account Settings](https://uxpatterns.dev/patterns/authentication/account-settings),
  accessed 2026-10-17, confidence: Low, tier: Established).

### Asmita-specific
Deletion must reconcile with **GDPR Art. 17 right to erasure** and the retention model from the
`2026-10-08` region/GDPR research track, and with `M1.2` account **lifecycle/status** (the model
already has an account-status concept — deletion should be a **status transition** with a grace
window, not an immediate row drop, so it stays auditable and reversible). Data residency/retention
policy (`D017`) decides the grace length and what "delete" means (hard purge vs deactivation).

UX specifics for Asmita:

1. **Three-tier separation:** *Deactivate / disable* (reversible, calm) · *Delete account*
   (grace period, recoverable) · optionally *Export my data* (GDPR portability, non-destructive)
   placed **near but not inside** the danger zone.
2. **Confirmation ladder:** explain consequences → require step-up (password/passkey) → require a
   typed confirmation phrase on the truly destructive variant → explicit destructive-styled button
   (never the default focus).
3. **Always show the recovery path** and the grace deadline ("You can restore until <date>").
4. **Audit + outbox:** deletion is a mutation that must write audit + `iam.v1.*` in the same tx
   (`M1.7` pattern); the UI states this is logged (accountability).
5. **No dark patterns:** deletion is not hidden, not extra-scary beyond what's warranted, and the
   cancel is at least as prominent as the confirm.

> Conflicts noted: instant-hard-delete (some vendors) vs grace period (Atlassian/Okta/patterns).
> Asmita should adopt **grace period + step-up + typed confirmation**, configurable by tenant
> policy, defaulting to a safe window.
> Gaps: policy decides grace length; the exact default belongs to `D017`, not this report.
