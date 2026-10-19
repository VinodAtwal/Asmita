# Auth-flow UX patterns — wireframe foundations for UX.2

- **Date**: 2026-10-17
- **Type**: product / UX-pattern (cross-provider best practice for authentication surfaces)
- **For**: `UX.2` — auth-flow wireframes (pages A1–A16 of `019` §5.1), feeding `M2.3` (passkeys),
  `M2.4` (TOTP MFA), `M2.5` (registration/login/account flows).
- **Goals**: (1) establish current best-practice patterns for each auth-flow surface so the UX.2
  wireframes are evidence-based rather than invented; (2) settle the open interaction questions the
  design must answer — identifier-first vs password-first, when to prompt passkey enrolment, how
  attribute collection is staged, backup-code and recovery UX, consent-screen shape, and the
  error/empty/loading states; (3) flag accessibility (WCAG 2.2 AA) and security (anti-enumeration,
  credential-harvesting) constraints that the wireframes must respect.
- **Assumptions**: scope = `Asmita`'s own auth stack (server-rendered `html/template` + HTMX,
  no SPA); per-tenant branding applies to tokens but **not** custom CSS (019 §5.7 — auth pages
  A1–A16 excluded); consent is a custom `M2.5` page (019 §8 Q3; the engine renders no consent —
  `016` §7.6a, consent is a step in our login handler); pages live in the **auth shell**
  (minimal, centered, header logo/name only — `020c` §2) on the APPROVED `020`/`020a`/`020b`
  token/component contract with htmx 4 + strict CSP (`020` S6); access tokens are opaque and
  sessions are first-party. No geographic constraint; global SaaS.
- **Methodology**: parallel fan-out of five independent research axes (login, registration +
  attribute collection, passkey UX, MFA + recovery, consent + accessible states), each citation-
  disciplined and run independently, then synthesized here. Prior in-repo research consumed as
  context: `2026-10-16-technical-iam-ui-ia-and-rendering.md` (IA/route map) and
  `2026-10-16-technical-ui-tokens-components-and-rendering.md` (tokens/CSP). Axis notes are kept
  as siblings in `docs/research/2026-10-17-product-authn-flow-ux-patterns/`.
- **Confidence/tier legend**: per the research confidence ladder — **Primary** = specs, standards,
  official vendor docs, government design systems; **Established** = editorial publications and
  major-vendor engineering blogs; **Low** = forums, single-author blogs, library docs. Every
  Low-tier claim below is hedged inline; no critical claim rests on a Low-tier source alone.

**Executive summary.** The five axes converge on one architectural recommendation: Asmita's A1
should be **identifier-first** — a single identifier field whose second step is a *policy-driven
render* (password | passkey challenge | OTP entry | federated redirect), the pattern every
provider that has rebuilt its login UI since ~2020 chose precisely because the second step stopped
being "always a password" ([Okta — Identifier-first](https://developer.okta.com/docs/concepts/oie-idfirst-signin);
[Auth0 — Identifier First](https://dev.auth0.com/docs/authenticate/login/auth0-universal-login/identifier-first)).
Second, **passkey enrolment should be post-login progressive, never mandatory**: FIDO's research
found prompting *inside* the sign-in ceremony underperformed, while Microsoft's deployment data
(~25% nudge engagement; settings-only enrolment under 1%) and Yahoo! JAPAN's (97% of passkeys from
the post-login prompt) show the dismissible post-auth nudge is where adoption happens
([FIDO — Principles](https://www.passkeycentral.org/design-guidelines/principles);
[Microsoft — Convincing a billion users](https://www.microsoft.com/en-us/security/blog/2024/12/12/convincing-a-billion-users-to-love-passkeys-ux-design-insights-from-microsoft-to-boost-adoption-and-security/)).
Third, **email OTP is fallback-only**: vendors ship it as a primary passwordless path, but NIST
SP 800-63B-4 §3.1.3 and ASVS 5.0 prohibit email as an out-of-band authentication mechanism
(verification/recovery codes excepted) — Asmita's compliance story (M6.1) is measured against the
standards, not the vendors. Fourth, A5 is a custom consent page grouping `action:resource` scopes
into plain-language rows with a visible Deny (never a bare "×"), and every A1–A16 surface must be
OWASP-conformant on enumeration (uniform message, timing and status) and WCAG 2.2 AA on errors,
status announcements and paste-friendly OTP input. The remaining open decisions — enumeration
disclosure in identifier-first flows, stay-signed-in prominence, backup-code count, recovery
screen shape, MFA-after-passkey, and A5 per-scope checkboxes — are listed as §6 open questions
with recommendations for the UX.2 design doc.

---

## Key Findings

### Identifier-first sign-in is the modern default, and it is what future-proofs A2

The strongest cross-axis finding is a near-total industry convergence on **identifier-first**
architecture ("who are you" → "how will you prove it") among providers that have rebuilt their
login UI since ~2020. Okta documents the Identity Engine migration explicitly — "the first page
collects only the username (the identifier). The second page prompts for a password or another
authenticator" — and its rationale is the decisive one for Asmita: once the identifier is
submitted, Okta "evaluates the user's identity, applicable authenticators, identity providers, and
authentication policy", which "enables federated routing, passwordless flows, and discoverable
credential prompts"
([Okta Developer — Identifier-first sign-in experience](https://developer.okta.com/docs/concepts/oie-idfirst-signin);
[Okta Developer — Manage the identifier-first transition](https://developer.okta.com/docs/guides/oie-manage-id-first-signin/main)).
Auth0 ships the same two-step shape plus Home Realm Discovery (corporate domains redirect to the
enterprise IdP before any credential renders)
([Auth0 — Configure Identifier First Authentication](https://dev.auth0.com/docs/authenticate/login/auth0-universal-login/identifier-first));
Ory Kratos exposes it as a first-class config switch and states identifier-first "is required when
using B2B Organization login"
([Ory — Identifier first authentication](https://www.ory.com/docs/identities/sign-in/identifier-first-authentication));
ZITADEL's hosted Login V2 renders a loginname + *Continue* page with passkey-preferred method
ordering ([ZITADEL login](https://zitadel.com/login)). Keycloak remains the notable hold-out with
a single-page username+password form
([Keycloak login.ftl](https://github.com/keycloak/keycloak/blob/main/themes/src/main/resources/theme/base/login/login.ftl)),
which shows single-page password-first is still common in self-hosted software — but it is the
legacy shape, not the trajectory.

This suggests, for Asmita specifically: A1's identifier-only field is the only shape that
future-proofs A2. Because per-tenant policy (D017) may mandate passkeys, allow enterprise
federation by domain, or require TOTP, the A2 "step" must be a policy-driven render — password,
passkey challenge, OTP entry, or federated redirect — rather than a fixed password form. A
password-first single page would need re-architecture once M2.3 passkeys and M2.6 federation
ship. The FIDO Alliance reinforces the shape from the passkey side: sign-in workflows start with
an identifier input, and an email-only first screen (no password field) "helped foster the
perception that account creation and signing in with a passkey are simple and short processes"
([FIDO — UX Guidelines PDF (2023)](https://fidoalliance.org/wp-content/uploads/2023/05/FIDO-Alliance-UX-Guidelines-for-Passkey-Creation-and-Sign-ins.pdf)).

Related identifier decisions that fall out of this: the A1 input should carry
`autocomplete="username webauthn"` when passkeys exist so the browser surfaces passkey autofill
*on the first screen* (FIDO guideline above; Keycloak's conditional-UI implementation); email is
a permitted identifier but not the only one — "users should be permitted to use their email
address as a username, provided the email is verified during sign-up. Additionally, they should
have the option to choose a username other than an email address"
([OWASP — Authentication Cheat Sheet, Usernames](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html));
and server-side, email is a *routing hint* for home-realm discovery, not the identity key — the
federated key must be `(iss, sub)`, and accounts must never be auto-linked on email match alone
(same OWASP cheat sheet, Secure Federated Account Linking section).

### NIST SP 800-63B-4 and ASVS 5.0 are the compliance yardstick — and they override vendor defaults in three places

Asmita's M6.1 compliance evidence will be measured against NIST SP 800-63B-4 (final, July 2025 —
SP 800-63-3 was withdrawn 2025-08-01; any Asmita doc still citing 800-63-3 is stale) and OWASP
ASVS 5.0, and in three documented conflicts the standards override what vendors ship:

1. **Email as authentication.** NIST §3.1.3: "Email SHALL NOT be used for out-of-band
   authentication" — with the carve-out that confirmation/recovery codes "are not authentication
   processes" ([NIST SP 800-63B-4 §3.1.3](https://pages.nist.gov/800-63-4/sp800-63b/authenticators/));
   ASVS 5.0 V6.3.6 makes the same an L3 requirement
   ([ASVS 5.0 V6](https://github.com/OWASP/ASVS/blob/v5.0.0/5.0/en/0x15-V6-Authentication.md)).
   Auth0 and Okta nonetheless ship email OTP/magic-link as a primary passwordless path
   ([Auth0 — Email OTP](https://auth0.com/docs/authenticate/passwordless/authentication-methods/email-otp);
   [Auth0 — Passwordless Best Practices](https://auth0.com/docs/authenticate/passwordless/best-practices);
   [Okta — Configure the email authenticator](https://help.okta.com/oie/en-us/Content/Topics/identity-engine/authenticators/configure-email-authenticator.htm)).
   The likely difference is assurance framing: vendors sell email-OTP as low-friction B2C and pair
   it with "add MFA for sensitive operations"; NIST judges the authenticator itself (inbox
   compromise, SMTP interception) and caps it out of AAL2 single-factor use. *Recommended
   reading for Asmita*: email OTP is a tenant-policy-optional, fallback/low-assurance path — never
   the sole factor for AAL2-equivalent sessions, never a substitute for a required MFA step.
2. **Password rules.** NIST mandates paste and password managers ("SHALL allow the use of password
   managers and autofill"; SHOULD permit paste), forbids composition rules and periodic rotation,
   requires breached-password blocklist checking *with the reason for rejection shown*, sets
   ≥15-char single-factor / ≥8-with-MFA minimums, and forbids security questions entirely
   ([NIST — Password Verifiers](https://pages.nist.gov/800-63-4/sp800-63b/authenticators/)).
   These are direct A2 wireframe obligations: `autocomplete="current-password"`, a show-password
   control (NIST SHOULD; Login.gov ships it on [secure.login.gov](https://secure.login.gov/)),
   and a blocklist-rejection message that is specific ("this password appears in known breach
   lists") without leaking account state.
3. **Recovery strength.** NIST frames recovery as *less convenient than authentication by design*
   — "an account recovery event always causes one or more notifications to be sent to the
   subscriber", recovery "may involve extended waiting times", and recovery must be no weaker than
   primary authentication ([NIST §4.2](https://pages.nist.gov/800-63-4/sp800-63b/events/#recovery));
   OWASP adds that security questions are unacceptable
   ([OWASP — MFA Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Multifactor_Authentication_Cheat_Sheet.html)).
   GitHub's shipped behaviour — a documented multi-day wait for no-codes-left recovery, and an
   honest "you have permanently lost access" worst case
   ([GitHub — Recovering your account](https://docs.github.com/en/authentication/securing-your-account-with-two-factor-authentication-2fa/recovering-your-account-if-you-lose-your-2fa-credentials))
   — is the product shape of that principle and a model for A12's "no codes left" branch.

NIST also constrains sessions (bearer session secrets "SHOULD NOT be persistent"; "remember my
browser" may only shorten re-auth within policy limits, not replace authentication —
[NIST §5.1](https://pages.nist.gov/800-63-4/sp800-63b/session/)), rate limiting (≤100 consecutive
failures per authenticator as an upper bound; new secrets SHALL NOT reset the counter —
[NIST §3.2.2](https://pages.nist.gov/800-63-4/sp800-63b/authenticators/)), and — usefully for the
"too many attempts" screen — explicitly requires the *UI* to "provide clear, meaningful feedback
on the number of remaining allowed attempts" and say how long to wait
([NIST §8 customer experience](https://pages.nist.gov/800-63-4/sp800-63b.html#sec10)), which
softens OWASP's stricter anti-disclosure posture (see the enumeration finding below).

### Progressive attribute collection: staged registration with server-side as the only authority

Registration should be staged, not a single long form. NN/g and IxDF ground the principle —
progressive disclosure defers advanced/rarely-used content to a secondary screen, easing learning
and reducing errors, with the caveat to limit layers and avoid multiple paths to the same option
([NN/g — Progressive Disclosure](https://www.nngroup.com/articles/progressive-disclosure/?lm=training-wheels-user-interface&pt=article);
[IxDF — Progressive Disclosure](https://www.interaction-design.org/literature/topics/progressive-disclosure)).
Provider implementations confirm staged multi-step registration is the norm wherever custom
attributes exist: IBM Verify's Flow Designer builds registration from separate per-step User
Forms (email capture → email OTP verify → phone → password → profile)
([IBM Verify — multi-step registration](https://docs.verify.ibm.com/verify/docs/flow-designer-multi-step-registration));
Microsoft Entra External ID renders tenant-defined custom attributes as form fields inside sign-up
user flows ([Microsoft — add custom attributes to user flows](https://learn.microsoft.com/en-us/entra/external-id/user-flow-add-custom-attributes));
AWS Cognito enforces per-attribute validation rules server-side
([Cognito — custom-attribute multi-tenancy](https://docs.aws.amazon.com/cognito/latest/developerguide/custom-attribute-based-multi-tenancy.md)).

This maps cleanly onto Asmita's already-decided A6/A7 split: **A6** collects only the minimum to
create an account (identifier + auth-method choice per tenant policy), **A7** renders the per-tenant
attribute schema (M1.3 requiredness/sensitivity/read-only) as a secondary form. The load-bearing
rule is that the server is the *only* authority — client-side validation is a UX nicety (format,
presence) and must never be relied on for requiredness, sensitivity, uniqueness or abuse
prevention; server rejections must be field-associated where safe and preserve submitted values
except passwords. Email verification timing: the provider flows favour verifying **after email
capture, before final activation** (IBM Verify's verify step sits immediately after email entry) —
this prevents orphaned accounts on unreachable addresses and aligns with OWASP's "email permitted
as username only when verified at sign-up" rule. No comparative abandonment study was found, so
the early-verification reading is conservative, not proven. Auth0's progressive-profiling posture
(collect non-essential attributes over time, post-signup) is a useful adjacent strategy if a
tenant's required schema is large, but Asmita's A7 should still cover everything the tenant marks
required, because deferring *required* data past activation creates half-provisioned accounts.

### Passkey enrolment belongs after successful sign-in — dismissible, scheduled, never blocking

The most quantitatively evidenced finding of the passkey axis is about *when to ask*. FIDO's
first UX principle is to "prompt to create passkeys alongside account-related tasks" — account
creation, recovery, and settings — and FIDO states explicitly that "prompting to create passkeys
during the sign in experience didn't perform as well"; its research found jumping straight from
"enter email" to the OS "Create a passkey" dialog was "disorienting" and caused abandonment
([FIDO — Passkey Central Principles](https://www.passkeycentral.org/design-guidelines/principles)).
Against this, every major vendor ships prompts at/around sign-in — but as *dismissible
post-authentication nudges*, which is the reconciliation: Microsoft found ~25% of users who saw a
post-sign-in nudge engaged (five times pre-launch expectations), that "faster" and "more secure"
copy outperformed "easier sign in", and that settings-only enrolment produced under 1% of total
enrolments; their dismiss label is "Skip for now" and users are re-asked on a schedule rather
than permanently opted out
([Microsoft Security Blog — Convincing a billion users to love passkeys](https://www.microsoft.com/en-us/security/blog/2024/12/12/convincing-a-billion-users-to-love-passkeys-ux-design-insights-from-microsoft-to-boost-adoption-and-security/)).
Yahoo! JAPAN's published case study corroborates: 97% of passkeys created via the post-login
prompt vs ~3% via settings, with frequency capped per user (self-reported, Medium confidence —
[web.dev case study — Yahoo! JAPAN](https://web.dev/case-studies/yahoo-japan-passkeys)). Auth0
productises exactly this as "progressive enrollment" (skippable, 30-day cooldown, on by default)
and "local enrollment" (prompt after a cross-device sign-in to create a passkey *on the current
device*) ([Auth0 — Configure passkey policy](https://auth0.com/docs/authenticate/database-connections/passkeys/configure-passkey-policy);
[passkeys.dev — Bootstrapping](https://passkeys.dev/docs/use-cases/bootstrapping/)).

The conservative reading for Asmita's A8: enrolment is a **post-authentication step after a
successful non-passkey sign-in**, with additional moments at account creation (A6→A8), after
account recovery, and in account settings — FIDO's tested creation pattern being identifier-first
email → RP-owned confirmation page ("Create account… using *email*") → *then* the OS dialog,
where skipping the reassurance page caused abandonment
([FIDO — UX Guidelines PDF](https://fidoalliance.org/wp-content/uploads/2023/05/FIDO-Alliance-UX-Guidelines-for-Passkey-Creation-and-Sign-ins.pdf)).
A hard constraint shapes every passkey wireframe: the RP does not control the OS dialog's design
or text (FIDO states this outright), so A3/A8 must show an RP-owned **primer before** the dialog
and an RP-owned **confirmation after** it — a "handshake" that builds trust
([FIDO — Passkey Central Principles](https://www.passkeycentral.org/design-guidelines/principles);
[web.dev — Designing the UX of passkeys on Google accounts](https://web.dev/articles/passkey-google-ux)).
Copy should name the outcome and the upcoming biometric step, use the platform's word "passkey",
use exactly "Create a passkey" / "delete" to match platform screens, and avoid "passcode" entirely
([Android — User authentication with passkeys](https://developer.android.com/design/ui/mobile/guides/patterns/passkeys);
[Apple HIG — Managing accounts](https://developer.apple.com/design/human-interface-guidelines/managing-accounts)).

On the *sign-in* side (A3), the evidence supports both affordances: FIDO's research ranks
autofill (conditional UI on the identifier field) clearly first — many users never discover a
dedicated button ([Passkey Central — Sign in with a passkey](https://www.passkeycentral.org/design-guidelines/required-patterns/sign-in-with-a-passkey))
— while Auth0 defaults to "Passkey button & autofill" because autofill breaks when disabled
([Auth0 — passkey policy](https://auth0.com/docs/authenticate/database-connections/passkeys/configure-passkey-policy)),
Yubico recommends two explicit buttons for predictable shapes
([Yubico — Modal and Autofill Flow](https://developers.yubico.com/WebAuthn/Concepts/Passkey_Autofill/Implementation_Guidance/Modal_and_Autofill_Flow.html)),
and Chrome explicitly warns *against* immediate-mode on the dedicated sign-in page because it
suppresses the cross-device QR fallback exactly where users need it
([Chrome for Developers — Immediate UI mode](https://developer.chrome.com/docs/identity/ux-quick-signins)).
Recommended Asmita synthesis: conditional autofill on A1's identifier field as the default path,
plus a first-class "Sign in with a passkey" button (standard invocation) so cross-device QR and
security-key routes stay reachable. Failure handling must be quiet — `NotAllowedError` covers both
"cancelled" and "no credential" and should fall back to the backup method, never a dead end, and
never a *silent* downgrade to a non-phishing-resistant method
([OWASP — Passkey Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Passkey_Security_Cheat_Sheet.html)).

### TOTP enrolment: QR + manual secret + live-code verify is universal; backup codes are a design choice with a convergent default

Every surveyed provider implements TOTP enrolment as screen 1 = QR code with a manual-entry
fallback, screen 2 = live-code verification, and the verify step is normative — a factor is not
enrolled until a live code is confirmed
([Auth0 — User MFA Management](https://auth0.com/docs/get-started/universal-components/web/components/user-mfa-management);
[Supabase — TOTP](https://supabase.com/docs/guides/auth/auth-mfa/totp.md);
[Okta — Google Authenticator](https://help.okta.com/en-us/Content/Topics/Security/mfa/google-authenticator.htm);
[ZITADEL — MFA in a Custom Login UI](https://zitadel.com/docs/guides/integrate/login-ui/mfa),
which instructs: "For users that do not have a QR Code reader make sure to also show the secret").
The manual-secret path is not merely an accessibility fallback — it is *required* in the
same-device case where the QR is displayed on the phone that must scan it (Auth0 support publishes
a workaround whose only purpose is auto-switching mobile users to manual entry). A9 should treat
same-device enrolment as a first-class state: show the manual secret automatically on small
viewports. Clock drift is handled server-side with a ±1-step acceptance window — Primary-sourced
in Keycloak's "Look around window" default 1, a 90-second acceptance window
([Keycloak — OTP Policies](https://github.com/keycloak/keycloak/blob/main/docs/documentation/server_admin/topics/authentication/otp-policies.adoc))
— so the challenge screen should not promise a drift diagnosis it cannot make; a two-tier error
(generic "codes change every 30 seconds" on first failure, a date/time help affordance on
repeated failures) satisfies WCAG 3.3.3 without asserting an unverifiable cause. App labelling
should be app-neutral ("Google Authenticator, Microsoft Authenticator, 1Password — any app that
supports TOTP"), per OWASP's "standards-based approach… should be avoided [only] in favor of"
warning against proprietary authenticators
([OWASP — MFA Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Multifactor_Authentication_Cheat_Sheet.html)).

Backup codes are where providers genuinely disagree on count and consumption: Google ships 10
unordered single-use codes ([Google — Sign in with backup codes](https://support.google.com/accounts/answer/1187538?hl=en)),
GitHub 16 unordered ([GitHub — Configuring recovery methods](https://docs.github.com/en/authentication/securing-your-account-with-two-factor-authentication-2fa/configuring-two-factor-authentication-recovery-methods)),
Keycloak 12 consumed *in sequence* ([Keycloak — Recovery Codes](https://github.com/keycloak/keycloak/blob/main/docs/documentation/server_admin/topics/authentication/recovery-codes.adoc)),
Auth0 a single rotating code that must be re-saved immediately after use
([Auth0 — Configure Recovery Codes](https://auth0.com/docs/secure/multi-factor-authentication/configure-recovery-codes-for-mfa)).
NIST mandates only ≥64-bit entropy and single-use semantics, never a list length
([NIST §4.2.1.1](https://pages.nist.gov/800-63-4/sp800-63b/events/#savedrecovery)). Three of four
multi-code providers converge on **unordered any-code-once, 10–16 codes** — the recommended
Asmita default; the Auth0 single-code model forces a re-save ceremony at the worst moment and
leaves no slack if a code is mistyped into a phishing site. The display UX converges too: a
**display-once list with copy/download and an "I have saved these codes" acknowledgement checkbox**
(Keycloak makes the checkbox mandatory to complete setup; Auth0's component contract is literally
"Display-once code list with a copy action and an 'I've saved my codes' confirmation"), a
hyphen-grouped format as a readability convention (no normative format exists in any spec), a
low-codes warning banner (Keycloak's Warning Threshold), and a "Used" in-place marker after
consumption (Ory's reference UI). Copy/download are not conveniences: WCAG 3.3.8 makes them
accessibility requirements — blocking paste in authentication fields fails the criterion
([W3C WAI — Understanding 3.3.8](https://www.w3.org/WAI/WCAG22/Understanding/accessible-authentication-minimum.html)).

### Recovery: non-enumerating request, single-use expiring tokens, sessions revoked, no security questions

The canonical recovery shape is request → side-channel → verify → reset → fresh sign-in, with
three OWASP prescriptions that directly bind A11/A12: return a **consistent message for existent
and non-existent accounts with uniform response time**, do not auto-log the user in after reset
("Don't automatically log the user in"), and invalidate existing sessions (ask, or do it
automatically) ([OWASP — Forgot Password Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Forgot_Password_Cheat_Sheet.html)).
The enumeration-safe copy should be proactive-positive — "If an account exists for this address,
we've sent recovery instructions" — because it reads as a normal confirmation while remaining
neutral; and the "sent" screen must appear after a fixed floor delay regardless of whether an
account existed. Ory and ZITADEL both expose the server-side switch that makes neutral copy
honest — `notify_unknown_recipients: false`
([Ory — Recover access to accounts](https://www.ory.com/docs/kratos/self-service/flows/account-recovery-password-reset))
and ZITADEL's `ignoreUnknownUsernames` login policy
([ZITADEL — Default Settings](https://zitadel.com/docs/guides/manage/console/default-settings)),
the latter being *stronger* than a neutral message because it defers the failure all the way to
the password step.

Token handling: vendor lifespans cluster at minutes-to-1h (Ory default 1h, examples at 15m);
ZITADEL's custom-login guidance prefers a **combined code + new-password screen with the code
prefilled** from the URL ("From a user experience perspective it is nice to prefill the
verification code") ([ZITADEL — Password Reset in a Custom Login UI](https://zitadel.com/docs/guides/integrate/login-ui/password-reset)).
A12 therefore needs three distinct states — valid → reset form; expired → "Request a new one"
re-entering A11; already used → same treatment — where used and expired may share a screen but
must not leak *which* condition occurred to an unauthenticated requester (OWASP requires
single-use tokens). Attribute collection must **not** live inside the reset form: no source makes
it part of password reset, and putting it there would extend the anonymous window where PII is
written before authentication is re-established; post-recovery settings is the right home. After
completion, surface "sign out of other devices?" rather than silently keeping sessions alive —
OWASP requires invalidating sessions after recovery, and Microsoft documents that password/MFA
reset alone leaves refresh tokens valid (community-tier restatement of official revoke-sessions
docs, flagged — [Microsoft Q&A](https://learn.microsoft.com/en-us/answers/questions/5826989/entra-id-user-governance-user-browser-session)).
Security questions are off the table entirely (NIST "SHALL NOT… knowledge-based authentication";
OWASP concurs).

Step-up (A13) has a clean sourced contract: OWASP names the sensitive actions (password change,
email change, disabling MFA, admin elevation) and requires "reauthentication with an existing
enrolled factor… Do not rely solely on the active session, as it may be hijacked"
([OWASP — MFA Cheat Sheet, Changing MFA Factors](https://cheatsheetseries.owasp.org/cheatsheets/Multifactor_Authentication_Cheat_Sheet.html));
NIST supplies the AAL session ceilings (AAL2 ≤24h overall / ≤1h inactivity; AAL3 ≤12h / ≤15min —
[NIST §2 Table 1](https://pages.nist.gov/800-63-4/sp800-63b/aal/)); Microsoft Entra's Conditional
Access "Every time" sign-in frequency is the product implementation for specific sensitive
actions ([Microsoft — session lifetime policies](https://learn.microsoft.com/en-us/entra/identity/conditional-access/concept-session-lifetime)),
while Entra's default 90-day rolling window is justified with a security insight worth putting in
the design doc: frequent unthinking credential prompts train users to supply credentials to
malicious prompts (same source, MFA-prompts page). The A13 wireframe shape: a modal re-prompt
that names the protected action, accepts only a factor already bound to the session, returns
focus to the interrupted form, and is not skippable.

### Consent (A5) is our page: grouped plain-language scopes, visible Deny, no reflection

Because Asmita owns the OP (D016) and the engine renders no consent (`016` §7.6a — consent is a
step in our login handler), A5 is entirely ours to design, and the evidence for its anatomy is
strong. OIDC Core makes consent a named step (`prompt=consent` "MUST prompt the End-User"), and
refusal is a *successful* protocol response — `access_denied` via redirect per RFC 6749 §4.1.2.1
([OIDC Core](https://openid.net/specs/openid-connect-core-1_0.html);
[RFC 6749](https://www.rfc-editor.org/rfc/rfc6749.html)) — so the page has exactly two terminal
outcomes, both redirects, and refusal must not be styled as a system failure. Required content:
client identity and publisher from the **stored client registration** (Microsoft: "the key details
of a consent prompt are the list of permissions the application requires and the publisher
information" — [Microsoft — permissions and consent](https://learn.microsoft.com/en-us/entra/identity-platform/permissions-consent-overview);
Google requires brand info that "must accurately represent the identity of your app" —
[Google — OAuth 2.0 production readiness](https://developers.google.com/identity/protocols/oauth2/production-readiness/policy-compliance)).

The most directly transferable rendering rule is Auth0's scope grouping: define scopes as
`action:resource_name` so `read:posts` + `write:posts` collapse to one line — "Posts: read and
write your posts" — because "the consent page groups scopes for the same API and displays all
actions in a single line"
([Auth0 — User consent and third-party applications](https://auth0.com/docs/get-started/applications/third-party-applications/user-consent-and-third-party-applications)).
This is a naming decision, not just a rendering trick: it only works mechanically if Asmita's
scope taxonomy is `action:resource` shaped, which should be recorded alongside the wireframe.
Microsoft adds a second transferable idea — separate **user-consent vs admin-consent display
names/descriptions per scope** ([Microsoft — Expose scopes](https://learn.microsoft.com/en-us/entra/identity-platform/scenario-protected-web-api-expose-scopes)),
mapping cleanly onto Asmita's tenant-admin vs citizen user seeing different prompts — and shows
how standard scopes render to humans (`openid` → "Sign you in") —
[Microsoft — Scopes and permissions](https://learn.microsoft.com/en-us/entra/identity-platform/scopes-oidc).
Allow/Deny: Auth0's consent SDK exposes exactly `accept()`/`deny()`; the Deny must be a clearly
visible secondary control, never a bare "×" — a hidden deny turns a choice into coercion
([Auth0 ACUL consent screen](https://auth0.com/docs/libraries/acul/react-sdk/API-Reference/Screens/consent)).
Per-scope checkbox down-select has **no Primary source** mandating it (only a flagged Low-tier
vendor blog — [PropelAuth](https://www.propelauth.com/post/good-consent-screen-for-oauth-and-mcp));
Auth0 documents that users may already receive downscoped grants and apps must handle reduced
functionality ([Auth0 — Scopes](https://auth0.com/docs/get-started/apis/scopes)) — recommend
deferring checkboxes from the initial wireframe. Withholding `logo_uri` until the publisher is
verified is independently supported by Google's unverified-app table
([Google — OAuth app state overview](https://developers.google.com/identity/protocols/oauth2/production-readiness/overview)).

The security constraint that binds A5, A15 and A16 together is **no reflection**: `client_id`,
`client_uri`, `logo_uri` and any free-text parameter must resolve from the stored registration,
never the request — otherwise the consent/error page becomes a phishing vector inside Asmita's
own origin (Auth0's `open_redirect_protection` is the product version of this rule —
[Auth0 — Open redirect protection](https://auth0.com/docs/get-started/applications/open-redirect-protection)).
Every "return to app" / "continue" link must resolve to an exact-match registered `redirect_uri`
or an Asmita-internal same-origin route, per OWASP's unvalidated-redirects controls and RFC 9700
§4.1.1's exact-redirect_uri validation
([OWASP — Unvalidated Redirects](https://cheatsheetseries.owasp.org/cheatsheets/Unvalidated_Redirects_and_Forwards_Cheat_Sheet.html);
[RFC 9700](https://www.rfc-editor.org/rfc/rfc9700.html)).

### Enumeration countermeasures: OWASP-conformant default, with the identifier-first trade-off named

OWASP's rule is unambiguous — generic errors regardless of whether the ID, password, account
existence, or lockout state was wrong; uniform timing; uniform HTTP status — and ASVS 5.0 6.3.8
makes it an L3 requirement covering registration and forgot-password too
([OWASP — Authentication and Error Messages](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html);
[ASVS 5.0 V6](https://github.com/OWASP/ASVS/blob/v5.0.0/5.0/en/0x15-V6-Authentication.md)).
Keycloak's base theme ships `invalidUserMessage=Invalid username or password.` and makes
disabled-account messages *deliberately identical*
([Keycloak messages_en.properties](https://github.com/keycloak/keycloak/blob/master/themes/src/main/resources/theme/base/login/messages/messages_en.properties)).
Two residual channels deserve wireframe attention: a Keycloak forum thread documents enumeration
via *error placement* (message next to the username field for unknown users vs next to the
password field for wrong passwords — flagged Low-tier but consistent with OWASP's discrepancy
framing), meaning generic copy alone is insufficient; field-level `aria-invalid`/error anchoring
is itself a channel and must be uniform on A2. And identifier-first inherently changes the
calculus: Ory documents that by default it *reveals* account existence in identifier-first flows
for UX, with opt-in mitigation
([Ory — Identifier first, Account enumeration mitigation](https://www.ory.com/docs/identities/sign-in/identifier-first-authentication)).
This is a genuine standards-vs-product conflict; the recommended Asmita reading is
OWASP-conformant defaults (uniform error/timing/status, no field-placement leak), with the
identifier-first "user exists" signal accepted only where tenant policy cannot fully hide it (an
enterprise domain must redirect *somewhere*) — and that residual signal documented in the threat
model. The same uniform-response discipline applies to A11 and A6 (no "email already taken").

Rate limiting and lockout need a designed A2 state: NIST's ≤100-attempt ceiling with
increasing waits and bot challenges; OWASP's account-lockout-DoS caution (keep forgot-password
available even when locked) and preference for CAPTCHA *after* a few failures rather than from
the first attempt
([OWASP — Protect against automated attacks](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html)).
The layers must be split to reconcile OWASP's conflicting prescriptions — the HTTP layer stays
generic (no `Retry-After` bucket detail, per
[OWASP — Bot Management Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Bot_Management_Cheat_Sheet.html))
while the A2/A15 page copy may show a coarse human message ("Too many attempts. Try again in a
few minutes.") per WSTG's user-need guidance
([OWASP WSTG-ATHN-04](https://owasp.org/www-project-web-security-testing-guide/latest/4-Web_Application_Security_Testing/04-Authentication_Testing/04-Testing_for_Weak_Lock_Out_Mechanism)).

### Accessible error, empty and loading states are normative, not polish

WCAG 2.2 AA binds these screens from the first wireframe. The criteria that actually constrain
UX.2: **3.3.1 Error Identification (A)** — re-rendering a form with no text message fails;
**3.3.3 Error Suggestion (AA)** — its security carve-out is what authorises the single generic
"email or password is incorrect" message (suggesting which field leaked enumeration), while
format errors ("enter a 6-digit code") carry no leak and should be specific; **4.1.3 Status
Messages (AA)** — "session expired", "too many attempts" and loading states must be announced
via role/properties without receiving focus; **3.2.6 Consistent Help (A)** — the help/support
link sits in the same relative order on every auth page; **2.4.11 Focus Not Obscured** — error
banners must not hide under sticky headers; **3.3.8 Accessible Authentication (AA)** — copy/paste
must never be blocked in authentication fields and OTP codes must be pasteable
([W3C — WCAG 2.2](https://www.w3.org/TR/WCAG22/);
[W3C WAI — Understanding 3.3.8](https://www.w3.org/WAI/WCAG22/Understanding/accessible-authentication-minimum.html)).
The OTP input is the sharpest consequence: a single input with
`autocomplete="one-time-code"`, paste-friendly, `inputmode="numeric"`, never `type="number"`,
never auto-advancing focus per keypress — a six-box split input that blocks paste is the
explicit *failing* example in the Understanding doc; if a segmented visual is wanted for brand,
it must be an enhancement layer over one real input
([web.dev — Best practices for one-time code input](https://web.dev/articles/web-otp-best-practices)).

Loading/empty states have no auth-specific prescribed pattern (a genuine gap), but two sourced
constraints plus one conflict apply: the live region must exist in the DOM *before* it is
updated ([WAI-ARIA Authoring Practices — Live Regions](https://www.w3.org/WAI/ARIA/apg/patterns/alert/));
`aria-busy` delays announcements rather than making them ([MDN — aria-busy](https://developer.mozilla.org/en-US/docs/Web/Accessibility/ARIA/Reference/Attributes/aria-busy));
and marking a skeleton `aria-busy="true"` *suppresses* the very 4.1.3 announcement required when
content replaces it (documented in a Fluent UI issue — flagged Low-tier —
[fluentui#32974](https://github.com/microsoft/fluentui/issues/32974)). The reconciled three-part
pattern for every async auth surface: `aria-hidden` skeleton (visual only), an always-in-DOM
`role="status"` region announcing "Loading…", updated to the final message; focus moves only on
terminal error states. GOV.UK's component split applies directly — banners for system messages
(A15/A16), error-summary + field errors for form validation (A5, A2, A12), never mixed
([GOV.UK — Notification banner](https://design-system.service.gov.uk/components/notification-banner/);
[WebAIM — Form validation](https://webaim.org/techniques/formvalidation/)).

### Session-expiry (A16) and logout (A14) need named, honest surfaces

A16 is justified by both spec and UX evidence: OIDC's silent re-auth fails with `login_required`
when the OP session is also stale, and without state preservation the user loses their page
([OIDC Session Management](https://openid.net/specs/openid-connect-session-1_0.html));
NIST sanctions a pre-expiry warning ("the RP MAY alert the subscriber that the session is about to
be terminated… before the session expires" — [NIST §5.2](https://pages.nist.gov/800-63-4/sp800-63b/session/));
ZITADEL ships dedicated `sessionExpired` copy ("Your session has expired or requires
re-authentication. Please sign in again."); and Login.gov treats destination preservation as a
user-facing promise ("Same destination — You will still return to the… service you were trying to
access") ([zitadel en.json](https://github.com/zitadel/zitadel/blob/main/apps/login/locales/en.json);
[Login.gov — New Login.gov Experience](https://login.gov/new-user-interface)). No Primary source
mandates one presentation mode (dedicated page vs modal vs silent redirect) — a genuine gap —
but the dedicated interstitial is the only mode satisfying WCAG 4.1.3 and avoiding shared-device
content leaks; it should name the cause, show the pending action (from stored authorize-request
state, not a query string), and offer one primary action ("Sign in and continue") carrying the
original `state`/`nonce`/`code_challenge` through so client PKCE still passes. The
`prompt=none` constraint is the design's hard branch: when a client asks for `prompt=none` and
the user is not authenticated or has not consented, the OP **must not render A5/A15/A16 at all**
— immediate error redirect, UI branched before any page
([OIDC Core §3.1.2.1](https://openid.net/specs/openid-connect-core-1_0.html)).

A14 needs three distinguishable actions with escalating consequence: sign out (this device),
sign out of other sessions, and sign out everywhere (a *security* action with its own
confirmation that honestly states the latency — Microsoft's consumer UI warns "Signing out may
take up to 24 hours" — [Microsoft — Sign out everywhere](https://support.microsoft.com/en-us/accounts-billing/manage/how-to-sign-out-of-your-microsoft-account-everywhere)).
Merging them behind one button is the failure mode to avoid; OIDC RP-Initiated Logout separately
requires the OP confirmation step when a logout arrives without a valid `id_token_hint` (DoS
vector) ([OIDC RP-Initiated Logout](https://openid.net/specs/openid-connect-rpinitiated-1_0-01.html)).

### Branding and CSP: tokens only on A1–A16 — the constraint is already decided, and the evidence supports it

Per `019` §8 Q8 (decided 2026-10-16) and §5.7, tenant custom CSS applies to console/account
shells but **never to auth-critical pages A1–A16** — the credential-harvesting-overlay risk in a
shared-origin multi-tenant SaaS is exactly the threat class Google's unverified-app warnings and
Auth0's open-redirect protection exist to counter. Auth pages get the `020c` **auth shell**
(minimal, centered; header logo/name only) themed by the `020a` token knobs (logo, product name,
favicon, primary/accent colour, dark/light mode), under the `020` S6 strict CSP with htmx 4
(`hx-csp`/`safeEval`, no `unsafe-eval`). The wireframes must therefore express all state,
hierarchy and trust cues through tokens, component variants (`020b`) and copy — no bespoke CSS
hacks per tenant — and should treat "an unknown tenant theme renders as the neutral default" as a
designed state, not an accident. The precedent from the research: Google withholds `logo_uri`
until publisher verification, i.e. *less* branding is the secure default on trust-sensitive
surfaces, which is the same posture `019` §5.7 takes on auth pages.

---

## Recommended wireframe decisions for A1–A16

Page ids, routes and ownership from `019` §5.1; shell = auth shell (`020c`); tokens only, no
custom CSS on any row below. "Evidence" cites the shortest representative source; full citations
in §2 and §7.

| Page | Recommended interaction pattern | Key UI elements & states | Evidence |
| --- | --- | --- | --- |
| **A1** Sign-in (identifier) | Identifier-first: single field, *Continue* submit; policy decides step 2 | One identifier input (`autocomplete="username webauthn"`, per-tenant label "Email or username"); "or sign in with" divider below with tenant SSO buttons; "Register" link slot; no password field; loading state via `role="status"`; help link in fixed slot (WCAG 3.2.6) | [Okta id-first](https://developer.okta.com/docs/concepts/oie-idfirst-signin); [FIDO PDF](https://fidoalliance.org/wp-content/uploads/2023/05/FIDO-Alliance-UX-Guidelines-for-Passkey-Creation-and-Sign-ins.pdf) |
| **A2** Password step | Policy-selected credential render (password shown here when policy says password) | Password input (`autocomplete="current-password"`, paste allowed, show-password toggle); blocklist-rejection reason shown; single generic error ("Email or password is incorrect") with *no* field-placement or timing/status leak; "Forgot password?" link; throttle state = generic copy + optional CAPTCHA-after-failures + recovery link; "Sign in with a passkey" secondary path | [NIST verifiers](https://pages.nist.gov/800-63-4/sp800-63b/authenticators/); [OWASP errors](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html#authentication-and-error-messages) |
| **A3** Passkey sign-in | Conditional-UI primary + explicit button; quiet fallback | Autofill on A1 carries the default path; A3 renders for explicit "Sign in with a passkey" (standard invocation → OS dialog/QR); RP-owned primer before OS dialog; "Use another sign-in method" escape always present; `NotAllowedError` swallowed → fall back, never dead-end, never silent downgrade | [Passkey Central sign-in](https://www.passkeycentral.org/design-guidelines/required-patterns/sign-in-with-a-passkey); [Chrome immediate UI](https://developer.chrome.com/docs/identity/ux-quick-signins); [OWASP passkeys](https://cheatsheetseries.owasp.org/cheatsheets/Passkey_Security_Cheat_Sheet.html) |
| **A4** MFA challenge | Single-step challenge; per-policy method choice; no skip when required | Single OTP input (`autocomplete="one-time-code"`, `inputmode="numeric"`, paste-friendly; segmented visual only as enhancement over one real input); "Use a backup code" alternate path; two-tier error (first: "Codes change every 30 seconds"; repeat: date/time help); required-mode has no skip; optional-mode "Skip for now" per policy | [web.dev OTP](https://web.dev/articles/web-otp-best-practices); [Keycloak OTP policies](https://github.com/keycloak/keycloak/blob/main/docs/documentation/server_admin/topics/authentication/otp-policies.adoc); [NIST §8](https://pages.nist.gov/800-63-4/sp800-63b.html#sec10) |
| **A5** Consent | Custom page; grouped plain-language scopes; two terminal redirects | Stored-registration client identity (+ logo only if verified); one row per resource with concatenated `action:resource` actions ("Posts: read and write your posts"); per-scope description line where blast radius differs; user vs admin display strings; "Allow" primary + visible "Deny" secondary (never "×"); signed-in user shown with switch affordance; no per-scope checkboxes in v1; zero request-reflected strings | [Auth0 consent grouping](https://auth0.com/docs/get-started/applications/third-party-applications/user-consent-and-third-party-applications); [Microsoft consent](https://learn.microsoft.com/en-us/entra/identity-platform/application-consent-experience); [OIDC Core](https://openid.net/specs/openid-connect-core-1_0.html) |
| **A6** Registration start | Minimal staged start; identifier + auth-method choice | Identifier (email default, verified-before-activation); method choice per tenant policy (password or create-a-passkey, always a non-passkey path); FIDO reassurance page before OS passkey dialog; "If an account exists…" enumeration-safe duplicate handling is *not* used here if email-verification gates activation — no "already registered" reveal; inline format validation only, server authoritative | [NN/g progressive disclosure](https://www.nngroup.com/articles/progressive-disclosure/?lm=training-wheels-user-interface&pt=article); [IBM Verify multi-step](https://docs.verify.ibm.com/verify/docs/flow-designer-multi-step-registration); [FIDO PDF](https://fidoalliance.org/wp-content/uploads/2023/05/FIDO-Alliance-UX-Guidelines-for-Passkey-Creation-and-Sign-ins.pdf) |
| **A7** Attribute collection | Secondary form driven by tenant attribute schema (M1.3) | Fields rendered per requiredness/sensitivity/read-only; required first, optional/sensitive deferred but present before activation; server-side validation as only authority; field-associated safe errors; submitted values preserved (except secrets); email verified before final submit; progress indication (multi-step must feel progressive, not broken) | [Microsoft custom attributes](https://learn.microsoft.com/en-us/entra/external-id/user-flow-add-custom-attributes); [Cognito](https://docs.aws.amazon.com/cognito/latest/developerguide/custom-attribute-based-multi-tenancy.md); [Login.gov new UI](https://login.gov/new-user-interface) |
| **A8** Passkey enrolment | Post-authentication progressive nudge; RP handshake around OS dialog | Benefits-led primer before OS dialog (name the platform unlock feature when detectable, generic fallback); "Create a passkey" primary, "Skip for now" secondary with server-side re-ask schedule + cooldown; post-creation confirmation *page* (not toast); cross-device sign-in → local-passkey offer; capability probe before showing offer | [Microsoft passkeys](https://www.microsoft.com/en-us/security/blog/2024/12/12/convincing-a-billion-users-to-love-passkeys-ux-design-insights-from-microsoft-to-boost-adoption-and-security/); [FIDO Principles](https://www.passkeycentral.org/design-guidelines/principles); [passkeys.dev bootstrapping](https://passkeys.dev/docs/use-cases/bootstrapping/) |
| **A9** TOTP enrolment | Two screens: QR+manual, then live-code verify | QR code + always-visible "Can't scan?" manual secret (auto-shown on small viewports); app-neutral app list ("any TOTP app"); verify step with 6-digit single input; app-labelled method row in the methods hub afterwards | [ZITADEL MFA](https://zitadel.com/docs/guides/integrate/login-ui/mfa); [Auth0 MFA components](https://auth0.com/docs/get-started/universal-components/web/components/user-mfa-management); [Okta Google Authenticator](https://help.okta.com/en-us/Content/Topics/Security/mfa/google-authenticator.htm) |
| **A10** Backup codes | Display-once list + mandatory acknowledgement | 10–16 unordered codes, hyphen-grouped; copy + download (plain text); "I have saved these codes" checkbox gates completion; regeneration invalidates old set with warning; sits inside an authentication-methods hub, not standalone | [Keycloak recovery codes](https://github.com/keycloak/keycloak/blob/main/docs/documentation/server_admin/topics/authentication/recovery-codes.adoc); [Auth0 MFA components](https://auth0.com/docs/get-started/universal-components/web/components/user-mfa-management); [Google backup codes](https://support.google.com/accounts/answer/1187538?hl=en) |
| **A11** Recovery request | Neutral, uniform, duration-normalised | One identifier field; proactive-positive copy ("If an account exists… we've sent instructions"); fixed floor delay before success state; rate limit + CAPTCHA; no lockout on abuse; no security questions anywhere | [OWASP Forgot Password](https://cheatsheetseries.owasp.org/cheatsheets/Forgot_Password_Cheat_Sheet.html); [Ory recovery](https://www.ory.com/docs/kratos/self-service/flows/account-recovery-password-reset) |
| **A12** Recovery verify + reset | Combined code+password screen (prefilled code) → fresh sign-in → sessions question | Prefilled verification code (from URL, with `Referrer-Policy` hygiene); new password + confirm; three states (valid / expired / used) without leaking which; no auto-login after reset; completion screen offers "sign out of other devices?"; no-codes-left branch states the waiting period honestly, no spinner | [ZITADEL password reset](https://zitadel.com/docs/guides/integrate/login-ui/password-reset); [OWASP Forgot Password](https://cheatsheetseries.owasp.org/cheatsheets/Forgot_Password_Cheat_Sheet.html); [GitHub recovery](https://docs.github.com/en/authentication/securing-your-account-with-two-factor-authentication-2fa/recovering-your-account-if-you-lose-your-2fa-credentials) |
| **A13** Step-up / re-auth | Non-skippable modal naming the protected action | Header names the action ("Confirm it's you before changing your recovery email"); accepts only an already-bound factor; return focus to interrupted form on success; first-factor vs full AAL2 per action policy (D017) | [OWASP MFA factors](https://cheatsheetseries.owasp.org/cheatsheets/Multifactor_Authentication_Cheat_Sheet.html); [Microsoft session lifetime](https://learn.microsoft.com/en-us/entra/identity/conditional-access/concept-session-lifetime) |
| **A14** Logout | Confirmation with three escalating actions | "Sign out" (this device) primary; "Sign out of other sessions"; "Sign out everywhere" as distinct security action with own confirmation + latency honesty + "you'll be signed out here too" warning; OP confirmation only when `id_token_hint`-less RP-initiated logout arrives | [Microsoft sign out everywhere](https://support.microsoft.com/en-us/accounts-billing/manage/how-to-sign-out-of-your-microsoft-account-everywhere); [OIDC RP-Initiated Logout](https://openid.net/specs/openid-connect-rpinitiated-1_0-01.html) |
| **A15** Auth error | One page, two modes; neutral for user denial | **Attributable mode**: human headline + "Return to {client}" + `<details>` developer block (`error`/`error_description`/`error_uri`); **Unattributable mode** (invalid redirect_uri/unknown client): terminal, generic copy, no outbound link, help link only; `access_denied` styled neutral/amber, red reserved for genuine faults; lockout copy = coarse human message, generic HTTP layer | [RFC 6749](https://www.rfc-editor.org/rfc/rfc6749.html); [Auth0 open-redirect protection](https://auth0.com/docs/get-started/applications/open-redirect-protection); [OWASP Bot Management](https://cheatsheetseries.owasp.org/cheatsheets/Bot_Management_Cheat_Sheet.html) |
| **A16** Session-expired / continue | Dedicated interstitial, never an abrupt bounce | Heading focused on load (`role="alert"`, GOV.UK banner mechanics); "Your session has expired. Sign in again to continue." + pending action from stored authorize state; primary "Sign in and continue" preserving `state`/`nonce`/`code_challenge`; secondary cancel → `access_denied` to registered `redirect_uri`; optional pre-expiry warning (NIST §5.2); `prompt=none` branch renders nothing | [zitadel en.json sessionExpired](https://github.com/zitadel/zitadel/blob/main/apps/login/locales/en.json); [NIST §5.2](https://pages.nist.gov/800-63-4/sp800-63b/session/); [GOV.UK banner](https://design-system.service.gov.uk/components/notification-banner/) |

Cross-cutting states every row must draw: loading (`aria-hidden` skeleton + always-present
`role="status"`), empty (no factors enrolled / no codes generated), throttle, and the neutral
default-tenant-theme rendering. Copy principles throughout: platform word "passkey", never
"passcode" for account authentication ([Apple HIG](https://developer.apple.com/design/human-interface-guidelines/managing-accounts));
generic security errors; proactive-positive enumeration-safe phrasing; name outcomes, not
protocol vocabulary.

---

## Strategic recommendations

Ranked for Asmita specifically (product impact × cost-of-deferral):

1. **Adopt identifier-first with a policy-driven second step (A1/A2).** This is the single change
   that makes every later auth method — passkeys (M2.3), TOTP (M2.4), federation (M2.6), email
   OTP fallback — a *render decision* instead of a re-architecture. Every rebuilt provider made
   the same call ([Okta](https://developer.okta.com/docs/concepts/oie-idfirst-signin),
   [Auth0](https://dev.auth0.com/docs/authenticate/login/auth0-universal-login/identifier-first),
   [Ory](https://www.ory.com/docs/identities/sign-in/identifier-first-authentication)), Ory
   calls it *required* for B2B org login, and it is a precondition for home-realm discovery by
   domain. Deferring this decision to "later, when passkeys ship" is the expensive path.
2. **Make passkey enrolment post-login progressive, never mandatory (A8, with A6/recovery/settings
   as secondary moments).** The quantitative case is the strongest in this report: Microsoft ~25%
   nudge engagement vs <1% settings-only; Yahoo! JAPAN 97% via post-login prompt; FIDO's finding
   that mid-sign-in prompts underperform. Mandatory enrolment would contradict FIDO's freedom-of-
   choice principle and risk abandonment; settings-only contradicts the deployment data. Ship the
   dismissible nudge with a server-side re-ask schedule and cooldown, and put a recovery method
   guardrail in front of it (see rec 5).
3. **Treat email OTP as fallback-only, never a primary or AAL2-sufficient factor.** The
   vendor-vs-standards conflict is real and Asmita's side of it is determined by its own roadmap:
   M6.1 compliance evidence is NIST/ASVS-shaped, and both prohibit email as an OOB authentication
   mechanism. Passkeys and TOTP carry the possession/ phishing-resistant load; email codes remain
   valid for *verification and recovery* (the NIST carve-out) and as an explicit tenant-policy
   low-assurance path with a warning in the tenant-config docs.
4. **Build A5 as a custom consent page on an `action:resource` scope taxonomy, with grouped
   plain-language rows and a visible Deny.** The taxonomy decision (recording it alongside the
   wireframe) is load-bearing: without `action:resource` scopes, Auth0-style mechanical grouping
   is impossible and A5 degrades into judgement-call copy. Pair it with Microsoft's dual
   user/admin display strings (Asmita's tenant-admin vs citizen prompts) and the
   stored-registration-only reflection rule. Per-scope checkboxes are deferred.
5. **Ship the recovery/lockout spine as designed states, not afterthoughts: backup codes
   10–16 unordered display-once with acknowledgement; non-enumerating A11 with duration
   normalisation; A12 with honest waiting-period copy; A13 step-up modal on sensitive actions.**
   These are the surfaces auditors and support tickets both find first. NIST's UI mandates
   (remaining-attempts feedback, recovery notifications, waiting-times-honest) and OWASP's
   anti-enumeration rules are cheap to design in and expensive to retrofit; the backup-code count
   choice (10–16 unordered) follows 3-of-4 provider convergence and NIST's count-agnostic floor.
6. **Design every A1–A16 page on the token contract with the accessible-state triad built in.**
   Custom CSS is already excluded on auth pages (`019` §5.7) — the wireframes must prove that
   hierarchy, trust and state are expressible in `020a` tokens + `020b` components alone, and
   must draw the loading/empty/error triad (`aria-hidden` skeleton + `role="status"`,
   GOV.UK error-summary vs banner split, paste-friendly OTP) from the first pass. Retrofits of
   WCAG 3.3.8 and 4.1.3 after HTML exists routinely break the visual design.

---

## Risks and uncertainties

**Conflicts between sources (both sides, then the recommended reading for Asmita):**

1. **Email OTP as primary auth** — Auth0/Okta product docs ship it as a primary passwordless path;
   NIST SP 800-63B-4 §3.1.3 + ASVS 6.3.6 prohibit email as an OOB authentication mechanism
   (recovery/verification codes excepted). Recommended reading: standards win for Asmita (rec 3);
   the vendor posture is a B2C-framing product choice paired with "add MFA for sensitive ops".
2. **Account-existence disclosure in identifier-first flows** — Ory defaults to revealing
   existence for UX with opt-in mitigation; OWASP/ASVS 6.3.8 require no observable difference at
   L3. Recommended reading: OWASP-conformant default, tenant opt-in to the UX-first behaviour
   only with documented risk acceptance; the HRD redirect residual is named in the threat model.
3. **"Stay signed in" prominence** — Entra/Okta treat persistence as an opt-in prompt; the CIS
   M365 benchmark recommends hiding the option entirely; Microsoft's consumer flow removed it.
   Recommended reading: post-success opt-in, policy-capped retention, suppressed on perceived
   shared/high-risk contexts (Entra's own compromise), never silent — NIST §5.1 caps what a
   remember-me cookie may do.
4. **Passkey prompt timing** — FIDO research: not during sign-in. Google/Microsoft/Auth0/Okta/
   Yahoo!: prompt at/around sign-in. Recommended reading: reconciled as blocking-mid-ceremony vs
   dismissible post-auth nudge; not a true contradiction (see §2 passkey finding).
5. **Passkey entry point** — FIDO: autofill ranks first, dedicated buttons are a fallback.
   Auth0/Yubico/VA.gov ship or recommend buttons; Chrome warns against immediate-mode on the
   sign-in page. Recommended reading: both — autofill default *and* a first-class button (cross-
   device QR needs an explicit invocation).
6. **Backup-code count/consumption** — 1 / 10 / 12 / 16 across Auth0/Google/Keycloak/GitHub,
   ordered vs unordered; NIST mandates neither. Recommended reading: 10–16 unordered any-code-once.
7. **`access_denied` styling** — neutral/amber (Basecamp: "it's not really an error") vs red
   error (zudoku). Recommended reading: neutral; red reserved for genuine faults.
8. **Lockout disclosure** — OWASP Bot Management: generic 429, no `Retry-After` bucket detail;
   WSTG-ATHN-04: reveal lockout state/remaining wait; NIST §8: give remaining-attempts feedback
   and wait time. Recommended reading: split layers — generic HTTP, coarse human page copy,
   NIST-style remaining-attempts feedback on the credential form itself.
9. **MFA after passkey** — web.dev: second factor adds no significant value after a passkey;
   Auth0's default keeps applying MFA policy regardless of method. Recommended reading: tenant
   MFA policy decision (D017/M2.4); A3 must not hard-code an MFA step after passkey success.
10. **Session-expiry presentation** — dedicated page vs modal vs silent redirect: no Primary
    source mandates any. Recommended reading: dedicated A16 page (WCAG 4.1.3 + shared-device
    privacy) — a design decision to record, not a standard to cite.
11. **`aria-busy` on skeletons** — delays announcements and can suppress the 4.1.3 completion
    announcement (Fluent UI issue, Low-tier). Recommended reading: `aria-hidden` skeleton +
    separate always-present `role="status"` region.

**Low-confidence claims (hedged, not load-bearing):** social/SSO button vertical order (only
forum/blog-tier sources — treat as tenant-priority decision); Microsoft consumer stay-signed-in
removal (gHacks only, Low); progressive-disclosure "80% rule" (Medium post, heuristic only);
Authsignal/Corbado/Authgear/PropelAuth/Systems-Hardening guidance (vendor/blog tier — used only
as corroboration); Yahoo! JAPAN figures (self-reported case study via web.dev); the NIST
"recovery ≥ primary" and "no syncable authenticators at AAL3" claims as cited via OWASP/Turnkey
rather than verified against NIST text this pass; Keycloak error-placement enumeration (forum,
but consistent with OWASP framing).

**Gaps (no source found):** empirical/NNg evidence on social-button order; verbatim current
Chrome/Safari/Firefox passkey dialog strings (platform-owned, version-drifting — any wireframe
depiction is illustrative); Login.gov's exact invalid-credential and rate-limit error copy;
provider *microcopy strings* for required-vs-optional MFA prompts (mechanics sourced, sentences
not); a normative backup-code grouping format; auth-form loading-state pattern beyond the WCAG
constraints; any source making attribute collection part of password reset; per-scope consent
checkbox mandate; multi-tenant per-tenant-RP-ID/branding passkey flows; enterprise admin-side
bulk passkey enrolment UX; GitHub's rendered consent-page copy.

---

## Open questions for the UX.2 design doc

Each becomes a §8 open question in the UX.2 design doc, with a recommended answer for the user
to confirm.

1. **A2 step architecture: fixed password form or policy-driven credential render?**
   *Recommended: policy-driven* — password | passkey | OTP | federated, selected by tenant policy
   after the A1 identifier. Rationale: Okta/Auth0/Ory identifier-first rationale (federated
   routing, passwordless, discoverable credentials need the identifier first);
   [Okta — Manage the identifier-first transition](https://developer.okta.com/docs/guides/oie-manage-id-first-signin/main).
2. **Enumeration default on A1/A2: OWASP-conformant (uniform everything) or Ory-style UX-first
   (reveal existence)?** *Recommended: OWASP-conformant default*, with an explicit per-tenant
   opt-in to the UX-first behaviour and the HRD-redirect residual documented in the threat model.
   Rationale: ASVS 6.3.8 is the M6.1 bar;
   [Ory — enumeration mitigation](https://www.ory.com/docs/identities/sign-in/identifier-first-authentication).
3. **Is email OTP offered at all, and as what?** *Recommended: tenant-policy-optional
   fallback/low-assurance only* — never sole factor for AAL2-equivalent sessions, never a
   substitute for required MFA; verification/recovery codes remain permitted (NIST carve-out).
   Rationale: [NIST §3.1.3](https://pages.nist.gov/800-63-4/sp800-63b/authenticators/) +
   [ASVS 6.3.6](https://github.com/OWASP/ASVS/blob/v5.0.0/5.0/en/0x15-V6-Authentication.md).
4. **"Stay signed in" on A2: present or absent?** *Recommended: post-success opt-in prompt*,
   retention window per tenant policy, suppressed on high-risk/shared-device signals; never a
   pre-auth checkbox default-on, never silent. Rationale: Entra post-success pattern + CIS
   hardening tension;
   [Entra KMSI](https://learn.microsoft.com/en-us/entra/fundamentals/how-to-manage-stay-signed-in-prompt);
   [NIST §5.1](https://pages.nist.gov/800-63-4/sp800-63b/session/).
5. **A1 SSO-button placement: below the identifier under an "or sign in with" divider, or above?**
   *Recommended: below* — identifier-first + HRD-on-Continue takes precedence for enterprise
   domains; buttons catch non-federated users. Evidence is Low-tier for the alternative; B2B
   context tilts the (weak) balance.
   [ZITADEL login](https://zitadel.com/login) shows the below-divider shape.
6. **A8 enrolment moments and cadence: which are in v1?** *Recommended: post-non-passkey-login
   nudge (primary) + account creation + settings; recovery as M2.x follow-up*; "Skip for now" with
   a server-side re-ask schedule and cooldown. Rationale: Microsoft/Auth0/Yahoo! data; FIDO
   freedom-of-choice. Cadence numbers (30-day cooldown etc.) are product config, not research.
7. **Recovery-method guardrail before passkey enrolment: required, optional, or per-tenant?**
   *Recommended: per-tenant policy, default on* — at least one recovery method (email verified /
   backup codes) enrolled before a passkey can be created. Rationale: OWASP "effective security
   … limited by its weakest recovery route" +
   [OWASP passkeys](https://cheatsheetseries.owasp.org/cheatsheets/Passkey_Security_Cheat_Sheet.html).
8. **A5 scope taxonomy: commit to `action:resource` naming in M2.1/M3.1?** *Recommended: yes*,
   recorded as a cross-task decision — Auth0-style mechanical grouping and Microsoft-style dual
   display strings both depend on it. Also confirm: no per-scope checkboxes in v1 (Low-tier
   evidence only; whole-request Allow/Deny).
9. **A12 shape: ZITADEL-style combined code+password screen (code prefilled from URL) or
   Ory-style separated states?** *Recommended: combined screen with prefill*, plus
   `Referrer-Policy: no-referrer` (or strict-origin) hygiene because the token rides in the URL
   query; separated expired/used states still exist as distinct A12 renders.
   [ZITADEL — password reset](https://zitadel.com/docs/guides/integrate/login-ui/password-reset).
10. **Backup codes: confirm 10, unordered, hyphen-grouped, display-once + acknowledgement
    checkbox, regenerate-invalidates-old-set?** *Recommended: yes* (3-of-4 provider convergence;
    NIST count-agnostic). Also decide whether A10 lives inside an authentication-methods hub page
    (recommended) or standalone.
11. **A13 step-up: which actions require it in v1, and first-factor vs full AAL2 per action?**
    *Recommended: v1 list = password change, recovery-email change, MFA disable, (later) admin
    elevation; factor = already-bound method; per-action AAL mapping lives in D017 tenant config,
    not hardcoded.* Rationale:
    [OWASP — Changing MFA Factors](https://cheatsheetseries.owasp.org/cheatsheets/Multifactor_Authentication_Cheat_Sheet.html).
12. **A14: ship "sign out everywhere" in v1?** *Recommended: yes, as the third escalating action
    with its own confirmation and latency-honesty copy*; the underlying revocation is M2.2 scope,
    the wireframe reserves the slot. Rationale: Microsoft's security-action framing; OWASP's
    post-recovery session invalidation links here.
13. **MFA after passkey success: suppress or keep per policy?** *Recommended: not hard-coded in
    A3; tenant MFA policy decides* (web.dev vs Auth0 conflict, §5.3). Requires the M2.4 policy
    model to know the method used (amr) — flag to M2.4, not a UX.2 decision alone.
14. **A16 pre-expiry warning ("your session will expire in 20s, extend?"): in v1 or post-M2.2?**
    *Recommended: post-M2.2* — NIST *MAY*s it; WCAG 2.2.1's 20-second rule binds when a visible
    timer exists; the dedicated expired interstitial is the v1 must-have. Defer the live warning
    until session-lifetime config (M2.2/D017) can drive it.

---

## Sources appendix

Deduplicated; tier per the confidence ladder. In-repo sources listed first.

**In-repo (APPROVED designs — Primary for Asmita):**

- `docs/designs/UX-design/019-page-inventory-and-ia.md` — A1–A16 inventory (§5.1); consent
  ownership (§8 Q3); branding/custom-CSS exclusion on auth pages (§8 Q8, §5.7).
- `docs/designs/UX-design/020-design-foundation.md` (+ `020a`, `020b`, `020c`) — token/shell/
  component contract; auth shell (`020c` §2); strict CSP + htmx 4 (`020` S6).
- `docs/designs/M2-authentication/016-oidc-op-core.md` — §7.6a: engine renders no consent; OTP/
  MFA/consent/attribute collection are steps in our login handler (`M2.5` owns).

**Standards & specs (Primary):**

- [NIST SP 800-63B-4 — Authenticators](https://pages.nist.gov/800-63-4/sp800-63b/authenticators/) · [Session](https://pages.nist.gov/800-63-4/sp800-63b/session/) · [AAL](https://pages.nist.gov/800-63-4/sp800-63b/aal/) · [Recovery events](https://pages.nist.gov/800-63-4/sp800-63b/events/#recovery) · [Full document](https://pages.nist.gov/800-63-4/sp800-63b.html) · [CSRC final record](https://csrc.nist.gov/pubs/sp/800/63/b/4/final)
- [OpenID Connect Core 1.0 errata set 2](https://openid.net/specs/openid-connect-core-1_0.html) · [OIDC Session Management 1.0](https://openid.net/specs/openid-connect-session-1_0.html) · [OIDC RP-Initiated Logout draft-01](https://openid.net/specs/openid-connect-rpinitiated-1_0-01.html) · [draft-03](https://openid.net/specs/openid-connect-rpinitiated-1_0-03.html)
- [RFC 6749](https://www.rfc-editor.org/rfc/rfc6749.html) · [RFC 9700](https://www.rfc-editor.org/rfc/rfc9700.html) · [IANA OAuth error registry](https://www.iana.org/assignments/oauth-parameters/oauth-parameters.xhtml#error)
- [W3C WCAG 2.2](https://www.w3.org/TR/WCAG22/) · [Understanding 3.3.8](https://www.w3.org/WAI/WCAG22/Understanding/accessible-authentication-minimum.html) · [Understanding 3.3.1](https://www.w3.org/WAI/WCAG22/Understanding/error-identification.html) · [Understanding 4.1.3](https://www.w3.org/WAI/WCAG22/Understanding/status-messages.html) · [WAI-ARIA live regions](https://www.w3.org/WAI/ARIA/apg/patterns/alert/)
- [W3C WebAuthn Level 3](https://www.w3.org/TR/webauthn-3/) · [W3C TPAC 2022 passkeys demos](https://www.w3.org/2022/09/TPAC/demos/passkeys.html) · [W3C webauthn cross-device-fallback explainer](https://github.com/w3c/webauthn/blob/main/explainers/cross-device-fallback-url.md)
- [IETF draft-contario-totp-secure-enrollment-02](https://datatracker.ietf.org/doc/html/draft-contario-totp-secure-enrollment-02) *(Internet-Draft)*

**OWASP (Established; cheat-sheet pages, Primary-adjacent):**

- [Authentication Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html) · [Forgot Password](https://cheatsheetseries.owasp.org/cheatsheets/Forgot_Password_Cheat_Sheet.html) · [Multifactor Authentication](https://cheatsheetseries.owasp.org/cheatsheets/Multifactor_Authentication_Cheat_Sheet.html) · [Passkey Security](https://cheatsheetseries.owasp.org/cheatsheets/Passkey_Security_Cheat_Sheet.html) · [Unvalidated Redirects](https://cheatsheetseries.owasp.org/cheatsheets/Unvalidated_Redirects_and_Forwards_Cheat_Sheet.html) · [Bot Management](https://cheatsheetseries.owasp.org/cheatsheets/Bot_Management_Cheat_Sheet.html) · [ASVS 5.0 V6](https://github.com/OWASP/ASVS/blob/v5.0.0/5.0/en/0x15-V6-Authentication.md) · [WSTG-ATHN-04 lockout](https://owasp.org/www-project-web-security-testing-guide/latest/4-Web_Application_Security_Testing/04-Authentication_Testing/04-Testing_for_Weak_Lock_Out_Mechanism)

**FIDO / passkeys.dev / web.dev / Chrome / MDN (Primary or Established):**

- [FIDO UX Guidelines PDF (2023)](https://fidoalliance.org/wp-content/uploads/2023/05/FIDO-Alliance-UX-Guidelines-for-Passkey-Creation-and-Sign-ins.pdf) · [Passkey Central Principles](https://www.passkeycentral.org/design-guidelines/principles) · [Sign in with a passkey](https://www.passkeycentral.org/design-guidelines/required-patterns/sign-in-with-a-passkey) · [Manage passkeys in settings](https://www.passkeycentral.org/design-guidelines/required-patterns/create-view-and-manage-passkeys-in-account-settings) · [Synced Passkey Deployment (2024)](https://fidoalliance.org/wp-content/uploads/2024/05/Synced-Passkey-Deployment_-Emerging-Practices-for-Consumer-Use-Cases_2024-May-31.pdf) · [Moderate Assurance paper](https://fidoalliance.org/wp-content/uploads/2023/06/FIDO_EDWG-Spring-2023_Paper-4_-Authentication-for-Moderate-Assurance-Use-Cases_FINALv3.docx-1FINAL.pdf)
- [passkeys.dev — Bootstrapping](https://passkeys.dev/docs/use-cases/bootstrapping/) · [Client Hints](https://passkeys.dev/docs/advanced/client-hints/)
- [web.dev — Discoverable credentials](https://web.dev/articles/webauthn-discoverable-credentials) · [Form autofill](https://web.dev/articles/passkey-form-autofill) · [Deployment checklist](https://web.dev/articles/passkey-checklist) · [Passkey management](https://web.dev/articles/passkey-management) · [Google accounts passkey UX](https://web.dev/articles/passkey-google-ux) · [WebOTP best practices](https://web.dev/articles/web-otp-best-practices) · [Yahoo! JAPAN case study](https://web.dev/case-studies/yahoo-japan-passkeys) *(Established)*
- [Chrome — Immediate UI mode](https://developer.chrome.com/docs/identity/ux-quick-signins) · [GoogleChrome modern-web-guidance passkeys](https://github.com/GoogleChrome/modern-web-guidance/blob/main/skills/modern-web-guidance/guides/passkeys/passkey-authentication.md)
- [Google — Passkeys user journeys](https://developers.google.com/identity/passkeys/ux/user-journeys) · [Android — passkeys pattern](https://developer.android.com/design/ui/mobile/guides/patterns/passkeys) · [Apple WWDC22 Meet passkeys](https://developer.apple.com/videos/play/wwdc2022/10092/) · [Apple HIG — Managing accounts](https://developer.apple.com/design/human-interface-guidelines/managing-accounts) · [Apple — Passkeys overview](https://developer.apple.com/passkeys/)
- [MDN — Passkeys](https://developer.mozilla.org/en-US/docs/Web/Security/Authentication/Passkeys) · [MDN — aria-busy](https://developer.mozilla.org/en-US/docs/Web/Accessibility/ARIA/Reference/Attributes/aria-busy) · [MDN — inputmode](https://developer.mozilla.org/en-US/docs/Web/HTML/Global_attributes/inputmode)

**IAM vendors & platforms (Primary unless noted):**

- Okta: [Identifier-first concept](https://developer.okta.com/docs/concepts/oie-idfirst-signin) · [Manage id-first transition](https://developer.okta.com/docs/guides/oie-manage-id-first-signin/main) · [Sign-in flows](https://help.okta.com/oie/en-us/Content/Topics/identity-engine/policies/about-sign-in-flows.htm) · [Email authenticator](https://help.okta.com/oie/en-us/Content/Topics/identity-engine/authenticators/configure-email-authenticator.htm) · [Google Authenticator MFA](https://help.okta.com/en-us/Content/Topics/Security/mfa/google-authenticator.htm) · [MFA enrollment policy](https://help.okta.com/en-us/Content/Topics/Security/policies/configure-mfa-policies.htm) · [Passkeys end-user experience](https://help.okta.com/oie/en-us/content/topics/identity-engine/authenticators/passkeys-end-user-experience.htm) · [WebAuthn integration](https://developer.okta.com/docs/guides/authenticators-web-authn/main/)
- Auth0: [Identifier First](https://dev.auth0.com/docs/authenticate/login/auth0-universal-login/identifier-first) · [Email OTP](https://auth0.com/docs/authenticate/passwordless/authentication-methods/email-otp) · [Passwordless best practices](https://auth0.com/docs/authenticate/passwordless/best-practices) · [Passkey policy](https://auth0.com/docs/authenticate/database-connections/passkeys/configure-passkey-policy) · [Passkeys](https://auth0.com/docs/authenticate/database-connections/passkeys) · [Native mobile passkeys](https://auth0.com/docs/authenticate/database-connections/passkeys/native-passkeys-for-mobile-applications) · [User MFA Management](https://auth0.com/docs/get-started/universal-components/web/components/user-mfa-management) · [User Passkey Management](https://auth0.com/docs/get-started/universal-components/web/components/user-passkey-management) · [My Account API](https://auth0.com/docs/manage-users/my-account-api) · [Recovery codes](https://auth0.com/docs/secure/multi-factor-authentication/configure-recovery-codes-for-mfa) · [Enable MFA](https://auth0.com/docs/secure/multi-factor-authentication/enable-mfa) · [Adaptive MFA](https://auth0.com/docs/secure/multi-factor-authentication/adaptive-mfa) · [Consent & third-party apps](https://auth0.com/docs/get-started/applications/third-party-applications/user-consent-and-third-party-applications) · [Customize consent prompts](https://auth0.com/docs/customize/login-pages/customize-consent-prompts) · [ACUL consent screen](https://auth0.com/docs/libraries/acul/react-sdk/API-Reference/Screens/consent) · [Scopes](https://auth0.com/docs/get-started/apis/scopes) · [Open redirect protection](https://auth0.com/docs/get-started/applications/open-redirect-protection) · [Redirect users](https://auth0.com/docs/authenticate/login/redirect-users-after-login) · [Universal Login experience](https://auth0.com/docs/authenticate/login/auth0-universal-login/universal-login-vs-classic-login/universal-experience) · [The Art of Consent Management](https://auth0.com/blog/the-art-of-user-consent-management-oauth/) *(Established)* · [All you need to know about passkeys](https://auth0.com/blog/all-you-need-to-know-about-passkeys-at-auth0/) · [Common passkey misconceptions](https://auth0.com/blog/common-developer-misconceptions-about-passkeys/)
- ZITADEL: [login](https://zitadel.com/login) · [MFA custom login UI](https://zitadel.com/docs/guides/integrate/login-ui/mfa) · [Password reset](https://zitadel.com/docs/guides/integrate/login-ui/password-reset) · [Hosted login](https://zitadel.com/docs/guides/integrate/login/hosted-login) · [Default settings](https://zitadel.com/docs/guides/manage/console/default-settings) · [en.json locale](https://github.com/zitadel/zitadel/blob/main/apps/login/locales/en.json) · [login policy terraform](https://registry.terraform.io/providers/zitadel/zitadel/latest/docs/resources/login_policy) *(Established)*
- Ory: [Identifier first](https://www.ory.com/docs/identities/sign-in/identifier-first-authentication) · [Username/email credentials](https://www.ory.com/docs/kratos/concepts/credentials/username-email-password) · [Account recovery](https://www.ory.com/docs/kratos/self-service/flows/account-recovery-password-reset) · [RecoveryFlow SDK](https://github.com/ory/sdk/blob/master/clients/kratos/python/docs/RecoveryFlow.md) · [Custom UI integration](https://www.ory.com/docs/kratos/bring-your-own-ui/custom-ui-basic-integration)
- Keycloak: [login.ftl](https://github.com/keycloak/keycloak/blob/main/themes/src/main/resources/theme/base/login/login.ftl) · [messages_en.properties](https://github.com/keycloak/keycloak/blob/main/themes/src/main/resources/theme/base/login/messages/messages_en.properties) · [OTP policies](https://github.com/keycloak/keycloak/blob/main/docs/documentation/server_admin/topics/authentication/otp-policies.adoc) · [Recovery codes](https://github.com/keycloak/keycloak/blob/main/docs/documentation/server_admin/topics/authentication/recovery-codes.adoc)
- Microsoft: [KMSI prompt](https://learn.microsoft.com/en-us/entra/fundamentals/how-to-manage-stay-signed-in-prompt) · [Permissions & consent](https://learn.microsoft.com/en-us/entra/identity-platform/permissions-consent-overview) · [Consent experience](https://learn.microsoft.com/en-us/entra/identity-platform/application-consent-experience) · [Scopes & permissions](https://learn.microsoft.com/en-us/entra/identity-platform/scopes-oidc) · [Expose scopes](https://learn.microsoft.com/en-us/entra/identity-platform/scenario-protected-web-api-expose-scopes) · [Error codes](https://learn.microsoft.com/en-us/entra/identity-platform/reference-error-codes) · [Session lifetime policies](https://learn.microsoft.com/en-us/entra/identity/conditional-access/concept-session-lifetime) · [MFA prompts & session lifetime](https://learn.microsoft.com/en-us/entra/identity/authentication/concepts-azure-multi-factor-authentication-prompts-session-lifetime) · [Custom attributes in user flows](https://learn.microsoft.com/en-us/entra/external-id/user-flow-add-custom-attributes) · [Prevent open redirects](https://learn.microsoft.com/en-us/aspnet/core/security/preventing-open-redirects) · [Register passkeys in Authenticator](https://learn.microsoft.com/en-us/entra/identity/authentication/how-to-register-passkey-authenticator) · [Sign out everywhere](https://support.microsoft.com/en-us/accounts-billing/manage/how-to-sign-out-of-your-microsoft-account-everywhere) · [Passkeys blog](https://www.microsoft.com/en-us/security/blog/2024/12/12/convincing-a-billion-users-to-love-passkeys-ux-design-insights-from-microsoft-to-boost-adoption-and-security/)
- Google: [Branding guidelines](https://developers.google.com/identity/branding-guidelines) · [OAuth production readiness policy](https://developers.google.com/identity/protocols/oauth2/production-readiness/policy-compliance) · [App state overview](https://developers.google.com/identity/protocols/oauth2/production-readiness/overview) · [Sensitive scope verification](https://developers.google.com/identity/protocols/oauth2/production-readiness/sensitive-scope-verification) · [Configure OAuth consent](https://developers.google.com/workspace/guides/configure-oauth-consent) · [Backup codes](https://support.google.com/accounts/answer/1187538?hl=en)
- GitHub: [Configuring recovery methods](https://docs.github.com/en/authentication/securing-your-account-with-two-factor-authentication-2fa/configuring-two-factor-authentication-recovery-methods) · [Recovering your account](https://docs.github.com/en/authentication/securing-your-account-with-two-factor-authentication-2fa/recovering-your-account-if-you-lose-your-2fa-credentials)
- Yubico: [Discoverable vs non-discoverable](https://developers.yubico.com/Passkeys/Passkey_concepts/Discoverable_vs_non-discoverable_credentials.html) · [Modal and Autofill flow](https://developers.yubico.com/WebAuthn/Concepts/Passkey_Autofill/Implementation_Guidance/Modal_and_Autofill_Flow.html) · [SP best practices](https://docs.yubico.com/hardware/yubikey-guidance/best-practices/sp-bestpractices-passkeys.html) · [Passkey FAQ](https://docs.yubico.com/hardware/yubikey-guidance/best-practices/all-faq-passkeys.html)
- Supabase: [TOTP MFA](https://supabase.com/docs/guides/auth/auth-mfa/totp.md) · [Invalid TOTP troubleshooting](https://supabase.com/docs/guides/troubleshooting/error-invalid-totp-code-entered-CukLCj)
- IBM Verify: [Multi-step registration](https://docs.verify.ibm.com/verify/docs/flow-designer-multi-step-registration) · [Custom attributes](https://docs.verify.ibm.com/verify/docs/work-with-users-and-groups-custom-attributes)
- AWS Cognito: [Custom-attribute multi-tenancy](https://docs.aws.amazon.com/cognito/latest/developerguide/custom-attribute-based-multi-tenancy.md)
- Duende: [Recovery code authentication](https://docs.duendesoftware.com/identityserver/identity/user-management/authentication/recovery-codes) *(Established)*
- Login.gov: [secure.login.gov](https://secure.login.gov/) · [Sign-in/sign-out buttons](https://developers.login.gov/user-experience/sign-in-sign-out) · [New login experience](https://login.gov/new-user-interface) · [Face or touch unlock help](https://www.login.gov/help/trouble-signing-in/authentication/face-or-touch-unlock/) · [Authentication methods](https://www.login.gov/help/create-account/authentication-methods/)
- VA.gov: [Create and use passkeys](https://www.va.gov/resources/create-and-use-passkeys-on-vagov/)
- CISA: [Four cybersecurity essentials](https://www.cisa.gov/resources-tools/resources/four-cybersecurity-essentials-businesses)
- Shopify: [Open redirect protection](https://shopify.dev/blog/open-redirect-protection) *(Established)*
- GOV.UK: [Notification banner](https://design-system.service.gov.uk/components/notification-banner/)
- WebAIM: [Form validation](https://webaim.org/techniques/formvalidation/) *(Established)*
- Home Office UCD manual: [uc-manual.homeoffice.gov.uk](https://uc-manual.homeoffice.gov.uk/) *(Established)*
- NN/g: [Progressive disclosure](https://www.nngroup.com/articles/progressive-disclosure/?lm=training-wheels-user-interface&pt=article) *(Established)* · IxDF: [Progressive disclosure](https://www.interaction-design.org/literature/topics/progressive-disclosure) *(Established)*
- NYU: [Web accessibility testing standards](https://www.nyu.edu/about/policies-compliance/accessibility-standards-and-practices/testing-standards-and-practices.html) *(Established)*
- CIS via Tenable: [CIS M365 5.1.2.5](https://www.tenable.com/audits/items/CIS_Microsoft_365_v3.0.0_E3_Level_2.audit:0ef9c8698566aec27f647c841fc6601b) *(Established, mirrored benchmark text)*
- Microsoft Q&A: [Entra browser session after reset](https://learn.microsoft.com/en-us/answers/questions/5826989/entra-id-user-governance-user-browser-session) *(Low — flagged)*
- basecamp-cli: [commit 16ff98a](https://github.com/basecamp/basecamp-cli/commit/16ff98a3bd10e700148bd72588a493625f3058f7) *(Low)* · zudoku: [OAuth error page](https://zudoku.dev/docs/oauth-error-page) *(Low)* · PropelAuth: [Good consent screen](https://www.propelauth.com/post/good-consent-screen-for-oauth-and-mcp) *(Low)* · Authsignal: [Passkey best practices](https://docs.authsignal.com/authentication-methods/passkey/best-practices-web) *(Established/vendor)* · [Enrolment UX mirror](https://www.passkeywebauthn.com/frontend-ux-and-conditional-mediation/passkey-enrolment-and-account-settings-ux/) *(Low)* · [Prebuilt UI](https://docs.authsignal.com/authentication-methods/passkey/prebuilt-ui) · Radix: [input-otp README](https://github.com/radix-ui/primitives/blob/main/packages/react/input-otp/README.md) *(Low)* · Fluent UI: [issue #32974](https://github.com/microsoft/fluentui/issues/32974) *(Low)* · Corbado: [identifier-first passkey login](https://docs.corbado.com/passkey-ui-flows/native/passkey-login/identifier-first) *(Low)* · Authgear: [TOTP mistakes](https://www.authgear.com/post/5-common-totp-mistakes) *(Low)* · gHacks: [Microsoft sign-in change](https://www.ghacks.net/2025/01/22/microsoft-changes-account-sign-in-system-to-keep-users-logged-in-automatically) *(Low)* · Turnkey: [MFA recovery](https://docs.turnkey.com/features/authentication/mfa/enforcement-and-recovery) *(Established/vendor — NIST claim Medium)* · Systems Hardening: [Enterprise passkey rollout](https://www.systemshardening.com/articles/cross-cutting/passkey-enterprise-rollout-security/) *(Low)* · Authgear: [Passkey lessons](https://www.authgear.com/post/4-things-we-learned-supporing-passkeys/) *(Low, 2022)*
