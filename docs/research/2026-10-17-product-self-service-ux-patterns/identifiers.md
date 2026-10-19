# Axis 4 — Email / identifier change (B4)

## Findings

This is the highest-risk self-service screen, and there is a canonical normative flow. **OWASP's
"Changing Registered Email Address"** cheat sheet is the primary source:

1. **Re-authenticate** the user before accepting the new address.
2. **Require MFA / step-up** for the change (a second, independent check).
3. Send **two nonces** — one to the **old** address (notification + negate link) and one to the
   **new** address (verify link) — so both old and new owners consent.
4. **Notify the old address** of the change with a "this wasn't me" reversal link.
5. **Verify ownership of the new address** before it becomes effective.
6. **Invalidate active sessions / tokens** after the change and require re-login.
7. Apply **rate limiting / anti-enumeration** so the flow can't be used to probe accounts.

([OWASP — Changing Registered Email Address](https://cheatsheetseries.owasp.org/cheatsheets/Changing_Registered_Email_Address_Cheat_Sheet.html),
accessed 2026-10-17, confidence: High, tier: Primary). OWASP's Authentication Cheat Sheet adds the
blanket rule that sensitive changes require re-authentication
([OWASP — Authentication Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html),
accessed 2026-10-17, confidence: High, tier: Primary).

Vendor implementations confirm the shape with variations:

- **Firebase Auth** exposes a *verify-before-update* email change (`verifyBeforeUpdateEmail`) —
  the new address must be verified before it takes effect, and the app is told the user is in a
  pending state ([Firebase — Manage Users](https://firebase.google.com/docs/auth/admin/manage-users),
  accessed 2026-10-17, confidence: High, tier: Primary).
- **Keycloak** added *"Forcing users to re-authenticate before updating email"* and an
  **update-email** action requiring verification
  ([Keycloak — Server Admin: account update](https://www.keycloak.org/docs/latest/server_admin/index.html),
  accessed 2026-10-17, confidence: High, tier: Primary).
- **Microsoft Entra** requires that a user who must use MFA also keeps a **verified** email,
  reinforcing "verified identifier" as a first-class state
  ([Microsoft Learn — set up MFA](https://learn.microsoft.com/en-us/entra/identity/authentication/howto-mfa-userstates),
  accessed 2026-10-17, confidence: Medium, tier: Primary).
- A security advisory (MantisBT) documents the failure of an *unverified* email change as an
  account-takeover vector — evidence that verify-then-apply is not optional
  ([MantisBT — Security advisory (CVE), email change](https://mantisbt.org/bugs/view.php?id=26641),
  accessed 2026-10-17, confidence: Medium, tier: Primary).

For Asmita B4 the evidence mandates a **pending-state model**: the identifier does not change until
the new address is verified; meanwhile the screen shows *"Change pending — verify your new address"*
with resend/cancel, and the old address keeps working (and was notified). This aligns with `M1.3`'s
sensitivity/read-only model (email is a sensitive, verified identifier that is typically read-only
or change-with-verification, not freely editable). It also consumes the **A13 step-up** and the
email-delivery seam (authn module owns message delivery; B4 is the directory/self-service trigger).

UX specifics:

1. **Two-field, not one.** "New email" + "confirm new email" is common, but the stronger pattern
   is one field + verification email (reduces typo classes and matches verify-before-apply).
2. **Show the verified/pending distinction** as a status chip on the identifier row.
3. **Old-address notice copy** must be neutral and include a reversal path.
4. **Discovery of the change** belongs in the security log / audit viewer (`019` B10 / audit).

> Conflicts noted: some vendors let the new address apply immediately then verify (weaker);
> OWASP/Firebase/MantisBT evidence says verify-first. Asmita should adopt verify-first.
> Gaps: none of the sources prescribe the exact copy; Asmita owns wording (and must keep PII out of
> logs per STRUCTURE rule 7 / rule 3).
