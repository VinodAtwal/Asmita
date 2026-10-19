# Axis 5 — Credential / authenticator management hub (B5 passkeys, B6 TOTP, B7 backup codes)

## Findings

### Passkeys (B5)
Google's passkey user-journey documentation is the clearest normative-ish guide: list passkeys
**by source/device label** ("Pixel 7", "iCloud Keychain — MacBook Pro"), **number duplicates** so
the user can tell apart two keys on the same device, use **"Create a passkey"** (multiple allowed,
never "change"), and allow **delete**
([Google — Passkeys user journeys](https://developers.google.com/identity/passkeys/ux),
accessed 2026-10-17, confidence: High, tier: Primary). Okta's end-user passkey docs mirror this
with a **Security Methods** list, a **maximum of 10** passkeys, and a user-chosen **name** per key
([Okta — End-user passkeys](https://help.okta.com/en-us/content/topics/identity-engine/authenticators/end-user-passkeys.htm),
accessed 2026-10-17, confidence: Medium, tier: Primary). Microsoft's *manage saved passkeys* page
lists each passkey with **where it is saved**, an optional **last-used** time, **rename**, and
**remove**, and warns the user when they are about to remove their last passkey
([Microsoft — Manage saved passkeys](https://support.microsoft.com/en-us/account-billing/manage-saved-passkeys),
accessed 2026-10-17, confidence: Medium, tier: Primary). Yubico's WebAuthn best-practices
recommendation is the **two-key** rule: prompt users to register a backup authenticator and give
**ample warning** before removing the last one
([Yubico — WebAuthn best practices](https://developers.yubico.com/WebAuthn/WebAuthn_Best_Practices.html),
accessed 2026-10-17, confidence: Medium, tier: Established). Auth0's `UserPasskeyManagement`
component is a **card list** with add, revoke, `created_at`, and `last_used`, plus an explicit
**empty state** ("No passkeys registered yet")
([Auth0 — User Passkey Management](https://github.com/auth0/auth0-account-components),
accessed 2026-10-17, confidence: Low, tier: Established).

### TOTP authenticator app (B6)
The recurring shape is a **status card** ("Authenticator app — enabled / not set up") leading to a
setup wizard (QR + manual secret + verify code) and a remove action that requires the current code
or step-up. This matches the UX.2 sibling report's TOTP enrolment findings and `021`/A10; no new
conflicts. The important B6-specific points: allow **re-enrolment** (lost device), show **enabled
since**, and require **step-up to remove**.

### Backup codes (B7)
The strongest, most detailed evidence is **WSO2 Asgardeo's manage-backup-codes**:

- Generate **10 codes**, displayed once, with **Download** and **Copy** actions.
- Codes are a **recovery fallback**, not a primary factor.
- **Regenerate** requires a **confirmation dialog**; regeneration **invalidates old codes**.
- **Remove** requires a **confirmation dialog**.
- Critical: *"Backup codes are not valid for currently active sessions; terminate active sessions
  if you regenerate or remove them"* — the UI must offer to **terminate active sessions**
  ([WSO2 — Manage backup codes](https://wso2.com/asgardeo/docs/guides/account-configurations/account-recovery/backup-codes/),
  accessed 2026-10-17, confidence: High, tier: Primary).

**Logto** corroborates: 10 codes, the user **must confirm they have saved them**, regeneration is
available, and backup codes **cannot be the only sign-in method** — the user must have at least one
other factor
([Logto — Backup codes](https://docs.logto.io/docs/recipes/mfa/backup-codes/), accessed 2026-10-17,
confidence: Medium, tier: Primary). A Django library (`django-trench`) adds the *require a valid
current code to regenerate* pattern
([django-trench — CONFIRM_BACKUP_CODES_REGENERATION_WITH_CODE](https://django-trench.readthedocs.io/en/latest/settings.html),
accessed 2026-10-17, confidence: Low, tier: Established).

### Cross-cutting for the methods hub
The hub is a **list of method cards** (passkeys N, authenticator app on/off, backup codes
remaining), each a row linking to its dedicated page, with an explicit **empty state** and a
**"you may be locked out"** guard when removing a fallback. This is the "Security Methods" /
"Sign-in methods" organisation used by Okta, Google, and Keycloak (all sources above), and it is
consistent with `019`'s account nav and the `021` A9/A10 decisions.

> Conflicts noted: max passkey count differs (Okta 10; Google unbounded in docs). Asmita should
> pick and document a cap. Microsoft surfaces a 30-day "restricted" state if all passkeys are
> removed — a stricter recovery guard Asmita may or may not adopt.
> Gaps: no vendor publishes an accessible contract for the passkey *rename* dialog; reuse the
> generic confirm-dialog a11y rules (axis 9).
