# Axis 9 — Shell, navigation, confirmations & accessibility (cross-cutting)

## Findings

### Shell & navigation
The account area reuses the **account shell** defined in `020c` §3.3 (internal Primary): the
authenticated self-service chrome distinct from the admin console shell. The nav model evidenced by
Google/Microsoft/GitHub/Keycloak/Okta (all Primary, axes above) is a **small, task-grouped,
persistent sidebar/tab set**:

- Group 1 — **Overview** (hub).
- Group 2 — **Profile / Personal info** (B2).
- Group 3 — **Sign-in & security** (B3–B7: password, identifiers, passkeys, authenticator app,
  backup codes).
- Group 4 — **Activity / Devices** (B8 sessions, B9 connected apps).
- Group 5 — **Danger zone / Close account** (B10).

This matches `019`'s IA. Two shell rules matter for a11y and safety:

1. **Consistent navigation** — WCAG 2.2 **SC 3.2.3 Consistent Navigation** and **SC 3.2.6
   Consistent Help** (AA/A) require the nav order and any help affordance to be consistent across
   pages ([WCAG 2.2](https://www.w3.org/WAI/WCAG22/quickref/), accessed 2026-10-17, confidence:
   High, tier: Primary). A single shell template (HTMX partial swap of the content region) enforces
   this structurally.
2. **Sensitive actions get a step-up affordance**, not a silent action (§5.6 of `019`); the shell
   should host a reusable step-up modal/redirect so A13 is consistent everywhere.

### HTMX interaction model
Because Asmita uses server-rendered `html/template` + HTMX (no SPA), the relevant guidance is:
**swap-with-feedback**, **aria-live regions** for async results, and **progressive enhancement**
(the form posts and renders a full page without JS; HTMX only enhances)
([htmx — Accessibility](https://htmx.org/docs/#accessibility), accessed 2026-10-17, confidence:
Medium, tier: Primary). The base-components doc `020b` already fixes the feedback primitives; this
axis only confirms: every async save/revoke must announce via an `aria-live="polite"` (or
`role="status"`) region, and errors must move focus to the first error with `aria-describedby`
linking message→field.

### Confirmation dialogs (a11y contract)
The most concrete accessible-dialog guidance is the design-system docs:

- Use `role="alertdialog"` for destructive confirmations (draws attention), not plain `dialog`.
- **Initial focus goes to the least-destructive control (Cancel)** for destructive dialogs.
- **Focus returns** to the triggering control on close; focus is **trapped** while open.
- The **confirm button label is specific** ("Delete account"), never "OK"/"Yes"/"Are you sure?".
- The dialog has an accessible name tied to its heading.
([Adobe Spectrum — Alert dialogs](https://spectrum.adobe.com/page/alert-dialog/) and
[GitHub Primer — ConfirmationDialog](https://primer.style/product/components/confirmation-dialog/),
accessed 2026-10-17, confidence: High, tier: Primary).

This converges with NN/g's confirmation rules (axis 8) and WCAG 3.3.4.

### WCAG 2.2 AA criteria that bind this family
Enumerated so UX.3 can carry them per screen: **3.3.1 Error Identification**, **3.3.3 Error
Suggestion** (AA), **3.3.4 Error Prevention** (AA), **3.2.3 Consistent Navigation** (AA),
**3.2.6 Consistent Help** (A), **2.4.3 Focus Order**, **4.1.3 Status Messages** (AA) — the last is
the normative basis for the `aria-live` rule above
([WCAG 2.2 Quick Reference](https://www.w3.org/WAI/WCAG22/quickref/), accessed 2026-10-17,
confidence: High, tier: Primary).

### Branding boundary
Tenant branding applies to the account shell **but custom CSS never overlays security controls**
(`019` §5.7, internal Primary). The shell must expose the branding seam (`020a` 9 keys) while the
security controls (danger zone, step-up, confirmations) keep system styling so they cannot be
camouflaged or de-emphasised by tenant CSS — a security-UX requirement, not just aesthetics.

> Conflicts noted: design systems differ on default focus (some put focus on the dialog container);
> Primer/Spectrum's "focus Cancel for destructive" is the safer, more specific rule — adopt it.
> Gaps: htmx a11y docs are lighter than framework-specific ones; rely on WCAG + base components.
