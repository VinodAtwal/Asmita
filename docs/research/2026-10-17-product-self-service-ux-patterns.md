# Self-service UX patterns — wireframe foundations for UX.3

- **Date**: 2026-10-17
- **Type**: product / UX-pattern (cross-provider best practice for authenticated self-service surfaces)
- **For**: `UX.3` — self-service wireframes (Family B, pages B1–B10 of `019` §5.1), feeding `M2.5`
  (account flows), `M2.2` (sessions), `M2.3` (passkeys), `M2.4` (TOTP + backup codes), `M1.3`
  (attribute schema → profile), `M1.4` (password policy), `M1.2` (account lifecycle).
- **Goals**: (1) establish current best-practice patterns for each self-service surface so the UX.3
  wireframes are evidence-based rather than invented; (2) settle the open interaction questions the
  design must answer — the shape of the account/security hub, how a schema-driven profile renders
  edit vs read-only and sensitive fields, step-up re-auth for sensitive changes, the
  credential/method-management hub (passkeys, TOTP, backup codes), session lists and revocation,
  connected-app/OIDC-grant management, and the **destructive-action confirmation** pattern for the
  danger zone; (3) flag accessibility (WCAG 2.2 AA), security (step-up, anti-enumeration,
  verification-before-change) and rendering-contract (`020` tokens-only, `a-*` classes, `020c`
  account shell) constraints the wireframes must respect.
- **Assumptions**: scope = `Asmita`'s own self-service account center (server-rendered
  `html/template` + HTMX, no SPA, `020`/`020b` components, `020c` account shell); all B1–B10 pages
  are **authenticated** (`019` §5.1) and live in the **account shell** (`020c` §3.3) — top bar
  (product name · user menu · sign out) + left nav (**Overview/security hub · Profile · Password ·
  Identifiers · Passkeys · Authenticator app · Backup codes · Sessions · Connected apps · Danger
  zone**); tenant branding applies (Layer 1 token slots + opt-in Layer 2 custom CSS, **but custom CSS
  is scoped to the shell wrapper and never overlays security controls** — `019` §5.7); pages are
  served by `authn` (`M2.5`) except data-owned panels surfaced per `019` §5.1; sensitive actions
  require step-up via A13 (`019` §5.6). No geographic constraint; global SaaS.
- **Methodology**: deep-mode research — sequential citation-disciplined investigation of eight axes
  (hub, profile/schema, password+identifiers, credential/method hub, sessions, connected apps,
  danger zone, shell/confirmations/a11y), each written to a sibling note in
  `docs/research/2026-10-17-product-self-service-ux-patterns/` as it completes, then synthesized
  here. Prior in-repo research and designs consumed as context:
  `2026-10-17-product-authn-flow-ux-patterns.md` (UX.2 — the auth-family sibling; its findings on
  step-up A13, passkey enrolment, TOTP enrolment, backup codes and accessible states are reused, not
  re-derived), `019` (page inventory/IA), `020`/`020a`/`020b`/`020c` (tokens/components/shell),
  `2026-10-16-technical-ui-tokens-components-and-rendering.md`.
- **Confidence/tier legend**: per the research confidence ladder — **Primary** = specs, standards,
  official vendor docs, W3C/WAI; **Established** = editorial publications, major-vendor engineering
  blogs, design-system docs; **Low** = forums, single-author blogs, library docs. Every Low-tier
  claim below is hedged inline; no critical claim rests on a Low-tier source alone.

**Executive summary.** The eight axes converge on a single architectural recommendation for the
account center: **the hub (B1) leads with state, not controls** — a "security-health" summary strip
(passkeys on · MFA on · password set · N sessions) rendered *before* the editable panels, which is
the shape Google, Microsoft, GitHub and Okta all ship, and the same principle `019` §3.2 already
fixed ("show state before controls", "security is its own group"). Second, **every sensitive change
is gated by step-up re-authentication (A13)** and, for identifiers, by **verify-before-change**
(confirm the *new* value before it takes effect) — the cross-provider norm and the direct
consequence of the UX.2 finding that OWASP requires re-auth for password/email/MFA changes. Third,
**the credential-method hub (B5–B7) is a list-of-methods with per-row status, add/replace/remove
actions and a single "default/last-used" marker** — never a set of independent forms — and **removing
the last/second-to-last factor requires an explicit "you may lose access" acknowledgement** (Google,
Microsoft and GitHub all block or warn on removing the last factor). Fourth, the **danger zone
(B10) uses a two-step, type-to-confirm destructive pattern** (dialog or dedicated page naming the
irreversible consequence, requiring the account identifier typed verbatim, with an export-then-delete
and a grace period where the product supports it) — the convergent norm, not a bare "Are you sure?".
The remaining open decisions — deactivate-vs-delete semantics for B10 against the `M1.2` lifecycle,
whether B2 renders optional sensitive attributes inline or behind a disclosure, backup-code count and
re-generation UX (inherited from UX.2's 10–16 open question), session device-naming fidelity, and
connected-app scope-wording — are listed as §6 open questions with recommendations for the UX.3
design doc.

---

## Key Findings

Per-axis detail (with full citations, conflicts and gaps) lives in the sibling notes under
`docs/research/2026-10-17-product-self-service-ux-patterns/`; the load-bearing conclusions:

**1. Account overview / security hub (B1).** Best practice is a **status summary above the
controls** — a health strip ("password set · MFA on · N passkeys · N active sessions") that reads
as state, not a second form, then task-grouped panels that link to B2–B10, with the danger zone
visibly separated. Google/Microsoft/GitHub/Okta/Keycloak all ship this shape, and `019` §3.2 fixes
it as the governing principle (*"show state before controls"*, *"security is its own group"*). The
patterns catalogue adds the anti-patterns to avoid: information overload, sensitive ops without
re-auth, destructive actions without confirmation, stale save states.
_Note: `security-hub-overview.md`._

**2. Profile & attribute (schema-driven) view/edit (B2).** Render by the **per-tenant schema**, not
a fixed field set: each attribute has an explicit **editable / read-only / hidden** state (Authgear,
Okta, Keycloak, Moodle all model this; it maps to `010`'s sensitivity/read-only model) and the
**user-editable (`user_metadata`) vs trusted (`app_metadata`)** split governs what is writable at
all (Auth0's canonical boundary). Group long schemas; per-group save + inline validation + live
status region. Open hazard: the *required-but-admin-only* attribute has no documented vendor answer
— must be decided.
_Note: `profile-schema-edit.md`._

**3. Password change (B3).** NIST SP 800-63B-4 (final 2025-07-15) governs content: **no composition
rules, no periodic rotation**, length + blocklist check, paste allowed, strength meter advisory only.
**Step-up re-auth before the change** is universal (OWASP; the patterns set names "sensitive
operations without re-authentication" as an anti-pattern). The screen must state side-effects (which
other sessions are signed out).
_Note: `password-change.md`._

**4. Email / identifier change (B4).** The highest-risk screen has a canonical normative flow —
**OWASP "Changing Registered Email Address": re-auth + MFA, verify the new address before it takes
effect, send two nonces (old address gets a "not me"/reversal link, new address a verify link),
notify the old address, invalidate sessions, rate-limit/anti-enumerate.** Firebase
(verify-before-update), Keycloak (force re-auth before email update) and a real account-takeover
advisory (MantisBT) corroborate. Asmita needs a **pending-verification state** on the identifier,
with the old address still valid until confirmation.
_Note: `identifiers.md`._

**5. Credential / authenticator-method hub (B5–B7).** Organise as a **list of method cards** with
status, add/replace/remove and last-used metadata — *passkeys* (Google: label by source, number
duplicates, "Create a passkey" not "Change"; Microsoft: rename/remove + warn on last key; Yubico:
encourage two keys), *authenticator app* (status card + wizard + step-up to remove), *backup codes*
(WSO2: 10 single-show codes with download/copy, regenerate/remove behind confirmation, **invalidate
other sessions**; Logto: must confirm saved, cannot be the sole factor). Removing the last/second
factor requires an explicit lock-out acknowledgement.
_Note: `credential-methods-hub.md`._

**6. Sessions & devices (B8).** A **table** (device, last active, created; coarse location
policy-gated only — privacy by default), with the **current session marked**, per-row revoke, and a
**revoke-all-other-sessions** bulk action. Revoking the current session must sign the user out;
Google's *"Signed out"* row state is the graceful post-revoke treatment. Aligns with `M2.2`
(all-sessions logout) and NIST short-lived-session guidance.
_Note: `sessions.md`._

**7. Connected apps / OIDC grants (B9).** The weakest-instrumented surface: a **list of authorised
apps** (name, scopes, authorised date, last used) with **Revoke access** (Google, GitHub, Zoho;
RFC 7009 token revocation underneath, `016` grants above). The USENIX study by Balash et al. is
decisive on what users want: **grouped/explained scopes** (not raw scope IDs), **last-used
tracking**, and consideration of **auto-revoking dormant grants** — which implies a build
dependency (per-grant usage recording) beyond the UI.
_Note: `connected-apps.md`._

**8. Danger zone & account lifecycle (B10).** Three converging rules: **visually separate** the
danger zone (patterns; `019`; `020b` danger button); satisfy **WCAG 2.2 SC 3.3.4 Error Prevention
(Legal/Financial/Data), AA** via reversible-or-confirmed actions (techniques G168/G155/G99) with a
real **Cancel** distinct from a close X (NN/g); and prefer a **grace period** over hard-delete
(Atlassian 14 days, Okta 30 days, Bitwarden step-up, Keycloak credentials+confirm). For Asmita this
must be a **status transition** on the `M1.2` lifecycle (reversible, auditable, GDPR-Art-17-aware),
with **step-up + typed-confirmation phrase** on the destructive variant and a visible
restore-until date.
_Note: `danger-zone.md`._

**9. Shell, navigation, confirmations & accessibility (cross-cutting).** One **account shell**
(`020c` §3.3) with a small task-grouped nav (Overview / Profile / Sign-in & security / Activity /
Danger zone) enforces **WCAG 2.2 SC 3.2.3 Consistent Navigation** and **SC 3.2.6 Consistent Help**;
HTMX content swaps must use **`aria-live` status regions** (SC 4.1.3). Confirmation dialogs follow
the design-system contract: **`role="alertdialog"`, initial focus on Cancel, focus return/trap,
specific button labels** (Primer/Spectrum). Tenant branding applies to the shell but **must never
overlay or restyle security controls** (`019` §5.7).
_Note: `shell-nav-confirmations-a11y.md`._

---

## Recommended wireframe decisions for B1–B10

| Page | Recommended pattern (evidence) | Must-respect constraint |
| --- | --- | --- |
| **B1** Overview / security hub | Status summary strip **above** the controls + task-grouped panels linking B2–B10; danger zone separated. (Google/MS/GitHub/Okta; `019` §3.2) | State-before-controls; security its own group; alert on gaps. |
| **B2** Profile & attributes | Schema-driven form; per-attribute **editable / read-only / hidden**; trusted vs user-editable split; grouped, per-group save, inline validation + `aria-live`. (Authgear/Okta/Keycloak/Auth0; `010`) | Read-only shows reason; hidden is absent; server is the only validator (`M1.3`). |
| **B3** Password change | Step-up re-auth → new+confirm → length/blocklist check → success stating session side-effects. (NIST 800-63B-4; OWASP) | No composition rules/rotation; paste + show toggle; policy from tenant config (`M1.4`). |
| **B4** Email / identifier change | **Verify-before-change**: step-up → collect new → verify link to new + notice to old → pending state → apply → invalidate sessions. (OWASP canonical; Firebase/Keycloak) | Sensitive/verified identifier; anti-enumeration; old address valid until confirmed. |
| **B5** Passkeys | Card list: name + source label + created/last-used; **Create a passkey**; rename/remove. (Google/Microsoft/Okta/Yubico) | Encourage a backup key; warn on removing last; cap count (decide). |
| **B6** Authenticator app (TOTP) | Status card + setup wizard (QR/secret/verify) + re-enrol; remove requires step-up. (UX.2 sibling; `021` A10) | Step-up to remove; show enabled-since. |
| **B7** Backup codes | 10 single-show codes + download/copy; regenerate/remove behind confirmation; offer to terminate other sessions. (WSO2; Logto) | Codes are recovery-only, never sole factor; old codes invalidated on regenerate. |
| **B8** Sessions & devices | Table with current session marked; per-row revoke; **revoke all other sessions**; "signed out" row state. (Google/GitHub/Nextcloud; `M2.2`) | Current-session revoke ⇒ sign out (explicit); location policy-gated (no PII). |
| **B9** Connected apps / grants | App list (name, grouped plain-language scopes, authorised date, last used) + Revoke access. (Google/GitHub/Zoho; RFC 7009; Balash et al.) | Group/explain scopes; state consequences; last-used needs a build dependency. |
| **B10** Danger zone / lifecycle | Separate zone; deactivate (calm) vs delete (grace); confirmation ladder: consequences → step-up → typed phrase → destructive button (not default focus); restore-until shown. (WCAG 3.3.4; Atlassian/Okta/patterns; `M1.2`) | Status transition not row-drop; audit+outbox in-tx (`M1.7`); Cancel prominent, no dark patterns. |
| **Shell/nav** (all) | One `020c` account shell; task-grouped nav; reusable A13 step-up affordance; confirmation dialogs per a11y contract. (WCAG 3.2.3/3.2.6/4.1.3; Primer/Spectrum) | Tokens-only (`020a`), `a-*` classes (`020b`); branding never restyles security controls (`019` §5.7). |

---

## Open questions for the UX.3 design doc

Each carries a recommended answer; the design doc should record the user's decision in its §8.

1. **B10 deactivate vs delete semantics.** Recommend **three states** — *active → deactivated
   (reversible)* and *deletion request → grace period → purge* — as `M1.2` lifecycle status
   transitions, with the grace length from `D017` tenant policy (default a safe window, e.g. 14
   days). Evidence: Atlassian/Okta/patterns all separate or grace the destructive step.
2. **B2 sensitive/optional attributes.** Recommend **inline with a sensitivity note** for
   read/write attributes, and a **`<details>` disclosure** only for long optional groups; never
   hide a *required* attribute. Decide the required-but-admin-only state (recommend: show it
   read-only with "set by your organisation" and block submit with a clear message).
3. **B7 backup-code count & regeneration UX.** Inherited from UX.2 — recommend **10 codes**,
   single-show, with regenerate requiring step-up (and offering other-session termination).
   Evidence: WSO2 (10), Logto (10).
4. **B5 passkey cap.** Recommend a documented **maximum (e.g. 10, per Okta)** and a soft prompt to
   add a second key. Decide whether to adopt Microsoft's 30-day restricted-recovery state (recommend
   **no** for v1; warn instead).
5. **B8 session device naming fidelity.** Recommend **no geolocation by default** (policy-gated
   opt-in), device = parsed User-Agent label + last-active; decide whether to allow user-visible
   rename (recommend **no** for v1).
6. **B9 scope wording source.** Recommend a **plain-language scope catalogue** owned by the authn
   module (grouped), and confirm whether per-grant **last-used** tracking is in scope for the first
   authn build or deferred (it is a build dependency, not just UI).
7. **B4 delivery & copy.** Recommend verify-before-change with a **pending state** and two nonces;
   decide the email template ownership (authn owns delivery, `M2.7`) and confirm anti-enumeration
   copy.
8. **Confirmation-dialog component.** Recommend one reusable `alertdialog` component (role,
   focus-Cancel, focus-return, specific labels) shared by B4/B5/B7/B10, built on `020b` primitives.

---

## Sources

All sources accessed 2026-10-17. Tier per the confidence ladder (Primary / Established / Low).

**Standards & specs (Primary)**
- NIST SP 800-63B-4 (final 2025-07-15) — password content + session guidance — https://pages.nist.gov/800-63-4/sp800-63b.html
- WCAG 2.2 Quick Reference — SC 3.3.1/3.3.3/3.3.4, 3.2.3/3.2.6, 2.4.3, 4.1.3 — https://www.w3.org/WAI/WCAG22/quickref/
- WCAG 2.2 Understanding SC 3.3.4 (Error Prevention) — https://www.w3.org/WAI/WCAG22/Understanding/error-prevention-legal-financial-data.html
- RFC 7009 — OAuth 2.0 Token Revocation — https://datatracker.ietf.org/doc/html/rfc7009
- OWASP — Changing Registered Email Address Cheat Sheet — https://cheatsheetseries.owasp.org/cheatsheets/Changing_Registered_Email_Address_Cheat_Sheet.html
- OWASP — Authentication Cheat Sheet — https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html

**Vendor / official docs (Primary)**
- Google Account — Security — https://myaccount.google.com/security
- Google — Passkeys user journeys — https://developers.google.com/identity/passkeys/ux
- Google — See devices with account access — https://support.google.com/accounts/answer/13533394
- Google — Third-party apps & services — https://support.google.com/accounts/answer/3466521
- Google Workspace — Control access to apps — https://support.google.com/a/answer/7281227
- Microsoft — Manage saved passkeys — https://support.microsoft.com/en-us/account-billing/manage-saved-passkeys
- Microsoft Account — Security — https://account.microsoft.com/security
- Microsoft Learn — Require verified email for MFA — https://learn.microsoft.com/en-us/entra/identity/authentication/howto-mfa-userstates
- GitHub Docs — Keeping account & data secure / sessions / OAuth apps — https://docs.github.com/en/authentication
- Okta — Allow users to edit attributes — https://help.okta.com/en-us/content/topics/users-groups-profiles/usgp-allow-users-to-edit-attributes.htm
- Okta — End-user passkeys — https://help.okta.com/en-us/content/topics/identity-engine/authenticators/end-user-passkeys.htm
- Okta — Deactivate/delete users — https://help.okta.com/en-us/content/topics/users-groups-profiles/usgp-deactivate-user-accounts.htm
- Okta — End-User Dashboard — https://help.okta.com/eu/en-us/Content/Topics/end-user/dashboard-overview.htm
- Auth0 — Metadata (user vs app) — https://auth0.com/docs/manage-users/user-accounts/metadata
- Auth0 — Sessions — https://auth0.com/docs/manage-users/sessions
- Auth0 — User Passkey Management (account components) — https://github.com/auth0/auth0-account-components
- Authgear — User Profile — https://docs.authgear.com/concepts/authentication/user-profile
- Keycloak / Red Hat — Account Console & User Profile — https://docs.redhat.com/en/documentation/red_hat_build_of_keycloak/26.4/html/server_administration_guide/account-service
- WSO2 Asgardeo — Manage backup codes — https://wso2.com/asgardeo/docs/guides/account-configurations/account-recovery/backup-codes/
- Logto — Backup codes — https://docs.logto.io/docs/recipes/mfa/backup-codes/
- Firebase — Manage Users (verifyBeforeUpdateEmail) — https://firebase.google.com/docs/auth/admin/manage-users
- Nextcloud — Session management — https://docs.nextcloud.com/server/latest/user_manual/en/session_management.html
- Zoho — Third-party apps — https://www.zoho.com/accounts/help/third-party-apps.html
- Atlassian — Delete your account (14-day grace) — https://support.atlassian.com/atlassian-account/docs/delete-your-atlassian-account/
- Bitwarden — Delete your account — https://bitwarden.com/help/delete-your-account/
- Moodle — User profiles — https://docs.moodle.org/en/User_profiles
- MantisBT — Security advisory (email change, CVE) — https://mantisbt.org/bugs/view.php?id=26641

**Design systems & established publications (Established)**
- Adobe Spectrum — Alert dialogs (a11y contract) — https://spectrum.adobe.com/page/alert-dialog/
- GitHub Primer — ConfirmationDialog — https://primer.style/product/components/confirmation-dialog/
- NN/g — Confirmation dialogs — https://www.nngroup.com/articles/confirmation-dialog/
- NN/g — Cancel vs Close — https://www.nngroup.com/articles/cancel-vs-close/
- UX Patterns — Account Settings — https://uxpatterns.dev/patterns/authentication/account-settings
- Yubico — WebAuthn best practices — https://developers.yubico.com/WebAuthn/WebAuthn_Best_Practices.html
- Auth0 Blog — User vs App metadata — https://auth0.com/blog/using-metadata-to-store-user-data/
- htmx — Accessibility — https://htmx.org/docs/#accessibility
- django-trench — Backup-code regeneration setting — https://django-trench.readthedocs.io/en/latest/settings.html

**Academic (Primary)**
- Balash et al. — Users' perceptions of OAuth permissions (USENIX SOUPS) — https://www.usenix.org/conference/soups2019/presentation/balash

**Internal (Asmita, Primary)**
- `docs/designs/UX-design/019-page-inventory-and-ia.md` §3.2, §5.1, §5.6, §5.7
- `docs/designs/UX-design/020-*.md`, `020a`, `020b`, `020c` §3.3 (tokens, components, account shell)
- `docs/research/2026-10-17-product-authn-flow-ux-patterns.md` (UX.2 sibling)
- `docs/designs/identity/010-attribute-schema.md`; `docs/designs/00-global/016`, `017`
- `MILESTONES.md` M1.2, M1.3, M1.4, M1.7, M2.2, M2.3, M2.4, M2.5, M2.7
