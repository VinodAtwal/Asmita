# Axis: Modern sign-in / login flow UX patterns (pages A1, A2, A16)

- **Date accessed**: 2026-10-17 (all citations)
- **Scope**: What current IAM providers and standards recommend for the SIGN-IN surface of a
  multi-tenant SaaS IAM platform (Asmita): (a) identifier-first vs password-first vs
  single-field; (b) email/username as identifier; (c) passwordless / email OTP as primary or
  fallback; (d) SSO / social / federation button placement; (e) "remember me" and
  session-continue / `next=` destination preservation; (f) rate-limit / lockout / generic-error
  messaging and account enumeration; (g) NIST SP 800-63-4 / OWASP / CISA sign-in UX rules.
  Feeds `UX.2` wireframes for pages A1 ("sign-in identifier"), A2 ("password step") and A16
  ("session-expired / continue") of design `019` §5.1.
- **Method**: direct fetches of primary sources (NIST SP 800-63B-4 final HTML, OWASP
  Authentication Cheat Sheet, OWASP ASVS 5.0 V6, vendor docs for Auth0/Okta/Ory/ZITADEL/
  Keycloak/Microsoft Entra, Login.gov developer + sign-in pages, FIDO Alliance UX guidelines)
  plus web searches for secondary confirmation. All confidence tiers per the research
  confidence ladder.

---

## (a) Identifier-first vs password-first vs single-field: identifier-first is the modern default

The strongest and most consistent finding of this axis is that the leading identity providers
have converged on **identifier-first** ("who are you" → "how will you prove it") as the default
sign-in architecture, precisely because the second step is no longer always a password. Okta's
Identity Engine documents this as a deliberate migration from Classic Engine's single-page
username+password form: in Identity Engine, "the default sign-in experience changes… The first
page collects only the username (the identifier). The second page prompts for a password or
another authenticator," and the identifier-first flow is "the default for the Okta-hosted widget
in Identity Engine orgs" — while also being *policy-conditional*: a password-first experience
remains available if the global session policy establishes the session with a password
([Okta Developer — Identifier-first sign-in experience](https://developer.okta.com/docs/concepts/oie-idfirst-signin),
accessed 2026-10-17, confidence: High, tier: Primary;
[Okta Help — Sign-in flows](https://help.okta.com/oie/en-us/Content/Topics/identity-engine/policies/about-sign-in-flows.htm),
accessed 2026-10-17, confidence: High, tier: Primary). Okta's rationale is explicit: after the
identifier is submitted, "Okta evaluates the user's identity, applicable authenticators, identity
providers, and authentication policy," which "enables federated routing, passwordless flows, and
discoverable credential prompts"
([Okta Developer — Manage the identifier-first transition](https://developer.okta.com/docs/guides/oie-manage-id-first-signin/main),
accessed 2026-10-17, confidence: High, tier: Primary).

Auth0 offers the same architecture under the name "Identifier First Authentication," describing
the two-step approach ("when you authenticate to Google websites, you enter your email first,
click next, and then enter your password") with three configured variants: *Identifier + Password*
(single page), *Identifier First* (two steps, with Home Realm Discovery redirecting corporate
domains to the enterprise IdP), and *Identifier First + Biometrics* (identifier, then WebAuthn
prompt when the device supports it)
([Auth0 Docs — Configure Identifier First Authentication](https://dev.auth0.com/docs/authenticate/login/auth0-universal-login/identifier-first),
accessed 2026-10-17, confidence: High, tier: Primary). The multi-tenant relevance is direct:
identifier-first is what makes home-realm discovery ("user@acme.com → redirect to acme's IdP")
possible without a domain-suffix picker, because the domain is known before the second step
renders.

Open-source OPs match this. ZITADEL's hosted Login V2 renders a "Welcome back! / Enter your login
details / Loginname" page with a *Continue* submit and an "or sign in with" section for social/
enterprise IdPs, and after the loginname is submitted it queries the user's authentication methods
and — where several exist — "we prefer passkeys over any other method, so we redirect to
/passkey, second option is IDP, and third is password"
([ZITADEL login page](https://zitadel.com/login) and
[ZITADEL custom login UI readme](https://github.com/GrolarDan/zitadel-custom-ui/blob/main/apps/login/readme.md),
accessed 2026-10-17, confidence: Medium, tier: Primary the second is a community mirror of
ZITADEL's own apps/login flow; consistent with the official page and locale strings in
[zitadel/apps/login/locales/en.json](https://github.com/zitadel/zitadel/blob/main/apps/login/locales/en.json)
which show a `loginname` page whose submit label is "Continue"). Ory Kratos exposes this as a
first-class config switch: `selfservice.flows.login.style: identifier_first` vs `unified`, and
states that "identifier-first authentication is required when using B2B Organization login"
([Ory Docs — Identifier first authentication](https://www.ory.com/docs/identities/sign-in/identifier-first-authentication),
accessed 2026-10-17, confidence: High, tier: Primary).

Keycloak remains the notable hold-out: its default `login.ftl` renders username and password on
one page ("Sign in by entering your username and password"), with conditional WebAuthn
conditional-UI autofill (`autocomplete="username webauthn"`) when passkeys are enabled
([Keycloak base login theme](https://github.com/keycloak/keycloak/blob/main/themes/src/main/resources/theme/base/login/login.ftl),
accessed 2026-10-17, confidence: High, tier: Primary). This suggests "single-page password-first"
is still common in self-hosted software, but every provider that has rebuilt its UI since ~2020
(Okta OIE, Auth0 New Universal Login, ZITADEL V2, Ory) chose identifier-first.

The FIDO Alliance's research-backed UX guidelines reinforce identifier-first from the passkey
side: its sign-in workflow diagrams start with an identifier input, and it recommends "enable
autofill by adding `autocomplete="webauthn"` to the username input field" so password managers
can surface passkeys on the first screen; it also notes that beginning sign-in "with only a prompt
to enter an email address (no password field) helped foster the perception that account creation
and signing in with a passkey are simple and short processes that do not require passwords"
([FIDO Alliance — UX Guidelines for Passkey Creation and Sign-ins (PDF, 2023-05-25)](https://fidoalliance.org/wp-content/uploads/2023/05/FIDO-Alliance-UX-Guidelines-for-Passkey-Creation-and-Sign-ins.pdf),
accessed 2026-10-17, confidence: High, tier: Established).

*Analysis (not a sourced claim)*: for Asmita — where per-tenant policy may mandate passkeys,
allow enterprise federation via domain, or require TOTP — identifier-first is the only A1 shape
that future-proofs A2: the A2 "step" is then a policy-driven render (password | passkey
challenge | OTP entry | federated redirect) rather than a fixed password form. A pure
password-first single page would need re-architecture once passkeys/federation ship in M2.3/M2.6.

## (b) Email/username as identifier: email-as-username is permitted and widespread, with caveats

OWASP's Authentication Cheat Sheet states the current normative position plainly: "Users should
be permitted to use their email address as a username, provided the email is verified during
sign-up. Additionally, they should have the option to choose a username other than an email
address"
([OWASP — Authentication Cheat Sheet, "Usernames"](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html),
accessed 2026-10-17, confidence: High, tier: Established; corroborated by the same text in the
[OWASP GitHub source](https://github.com/OWASP/CheatSheetSeries/blob/master/cheatsheets/Authentication_Cheat_Sheet.md),
accessed 2026-10-17, confidence: High, tier: Primary). So the recommendation is not
"email-only" but "email allowed when verified, other identifiers also allowed."

In practice, every reference provider accepts email as the sign-in identifier: Login.gov's live
sign-in page asks for "Email address" then "Password" with a "Show password" control and a
"Forgot your password?" link
([secure.login.gov sign-in](https://secure.login.gov/), accessed 2026-10-17, confidence: High,
tier: Primary); Google's flow is email → Next → password (cited in Auth0's identifier-first doc,
above); Keycloak's base locale ships both `username=Username` and `usernameOrEmail=Username or
email` labels, letting realms choose
([Keycloak messages_en.properties](https://github.com/keycloak/keycloak/blob/master/themes/src/main/resources/theme/base/login/messages/messages_en.properties),
accessed 2026-10-17, confidence: High, tier: Primary). Ory Kratos goes further and supports
marking *both* username and email fields as password identifiers in a custom identity schema
(`"ory.sh/kratos": { credentials: { password: { identifier: true } } }`), so a user may sign in
with either
([Ory Docs — Login and registration using passwords](https://www.ory.com/docs/kratos/concepts/credentials/username-email-password),
accessed 2026-10-17, confidence: High, tier: Primary). ZITADEL's locale strings show adaptive
labels per realm/org: "Username", "Username or phone number", "Username or email", "Loginname"
([zitadel en.json](https://github.com/zitadel/zitadel/blob/main/apps/login/locales/en.json),
accessed 2026-10-17, confidence: High, tier: Primary).

A caution adjacent to (b): when a tenant's users federate via enterprise IdP, the identifier
is often a corporate UPN or email whose *domain* drives routing; OWASP's federated-account-linking
guidance adds the related rule that the federated identity key must be `(iss, sub)` and "do not
automatically link accounts solely because their `email`… attributes match," because those claims
are not unique or stable
([OWASP — Authentication Cheat Sheet, Secure Federated Account Linking](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html#secure-federated-account-linking),
accessed 2026-10-17, confidence: High, tier: Established). This matters for A1's *server-side*
model (email is a routing hint, not the identity key) even though it does not change the visible
field label.

## (c) Passwordless / email OTP: supported as a first-class path by vendors, but constrained by standards for *assurance*

Both Auth0 and Okta ship email OTP / magic-link passwordless as a configurable primary path.
Auth0's passwordless email flow: user enters email → receives a one-time code (default 3-minute
expiry, only the newest code valid, only three failed entry attempts before a new code is
required); a *Disable Sign Ups* switch exists, but Auth0 warns that enabling it "may expose your
application to the threat of user enumeration attacks" and recommends against it
([Auth0 Docs — Passwordless Authentication with Email](https://auth0.com/docs/authenticate/passwordless/authentication-methods/email-otp),
accessed 2026-10-17, confidence: High, tier: Primary;
[Auth0 Docs — Passwordless Best Practices](https://auth0.com/docs/authenticate/passwordless/best-practices),
accessed 2026-10-17, confidence: High, tier: Primary). Auth0's best-practices page also states
the security caveat that matters for a B2B IAM: "if you use passwordless authentication, you also
implement Multi-factor Authentication (MFA) with a different factor when the user performs a
security-sensitive operation," because email transport is weak (unencrypted SMTP, providers that
do not verify identity). Okta's email authenticator accepts OTP or email magic link (EML); EMLs
"only work in the same browser on the same device," and Okta's admin doc warns that email "isn't
always transmitted using secure protocols" and may land in spam, recommending shorter challenge
lifetimes ("accepted best practice is 10 minutes or less")
([Okta Help — Configure the email authenticator](https://help.okta.com/oie/en-us/Content/Topics/identity-engine/authenticators/configure-email-authenticator.htm),
accessed 2026-10-17, confidence: High, tier: Primary;
[Okta Help — Email Authentication (MFA)](https://help.okta.com/en-us/Content/Topics/Security/mfa/email.htm),
accessed 2026-10-17, confidence: High, tier: Primary). Okta also supports fully passwordless
orgs (email/Okta Verify as primary authenticator) via app sign-in policies
([Okta Help — Set up a passwordless sign-in experience](https://help.okta.com/oie/en-us/Content/Topics/identity-engine/password-optional/password-optional-disabled.htm),
accessed 2026-10-17, confidence: High, tier: Primary).

**Standards conflict — flag this explicitly.** NIST SP 800-63B-4 (final, July 2025) says "**Email
SHALL NOT be used for out-of-band authentication** because it may be vulnerable to: access using
only a password; interception in transit or at intermediate mail servers; rerouting attacks" —
with the carve-out that "confirmation codes that are sent to validate email addresses or are
issued as recovery codes… are not authentication processes and not affected by the above
prohibition"
([NIST SP 800-63B-4 §3.1.3](https://pages.nist.gov/800-63-4/sp800-63b/authenticators/),
accessed 2026-10-17, confidence: High, tier: Primary). OWASP ASVS 5.0 makes the same point as a
Level-3 requirement: "Verify that email is not used as either a single-factor or multi-factor
authentication mechanism," noting "at the time of release, NIST SP 800-63 considers email as not
acceptable as an authentication mechanism"
([ASVS 5.0 V6 Authentication](https://github.com/OWASP/ASVS/blob/v5.0.0/5.0/en/0x15-V6-Authentication.md),
accessed 2026-10-17, confidence: High, tier: Primary).

```
Sources disagree: [Auth0/Okta product docs] ship email OTP/magic-link as a primary passwordless
sign-in method; [NIST SP 800-63B-4 §3.1.3 + ASVS 5.0 V6.3.6] prohibit email as an OOB
authentication mechanism (recovery/verification codes excepted).
Likely difference: assurance framing — vendors sell email-OTP as a low-friction B2C path and
pair it with "add MFA for sensitive actions"; NIST/ASVS judge the authenticator itself
(inbox-compromise, SMTP interception) and cap it out of AAL2/3 single-factor use.
Using: treat email OTP as a *tenant-policy-optional, fallback/low-assurance* path in Asmita —
never the sole factor for AAL2-equivalent sessions, never a substitute for the required MFA
step — and let passkeys/TOTP carry the phishing-resistant/possession load (consistent with
Asmita M2.3/M2.4 scope and CISA's phishing-resistant-MFA push).
```

## (d) Placement of SSO / social / federation buttons vs password

There is no single normative standard for vertical order, but the observed provider defaults and
the limited practitioner guidance cluster around two shapes, and the choice is strategic rather
than cosmetic:

1. **"Or sign in with" divider below the identifier field.** ZITADEL's hosted login puts the
   loginname field and *Continue* first, then a divider "or sign in with" and social/IdP buttons
   (its own login page shows Google/GitLab)
   ([ZITADEL login](https://zitadel.com/login), accessed 2026-10-17, confidence: High, tier:
   Primary). This pairs naturally with identifier-first + home-realm discovery: enterprise domains
   can still be auto-routed after Continue, while the buttons catch consumer-social users.
2. **Provider buttons above the credential form.** Auth0's legacy Lock widget showed social
   connections above username/password by default — a default many tenants have asked to reverse
   ([Auth0 Community — Changing the order of social providers](https://community.auth0.com/t/changing-the-order-of-social-providers-on-the-login-page/44549),
   accessed 2026-10-17, confidence: Low, tier: Low — forum thread, but documents the shipped
   default). Practitioner advice likewise says "it's a good practice to put your social login on
   top of the page and place the email password authentication below"
   ([uidesign.tips — Social Login](https://www.uidesign.tips/ui-tips/social-login), accessed
   2026-10-17, confidence: Low, tier: Low — opinion blog), while UX Stack Exchange answers
   explicitly condition the order on business priority ("if you prefer users to register using
   social media, put those choices on top… if you already have user data registered via email,
   email+password should be above")
   ([UX Stack Exchange](https://ux.stackexchange.com/questions/92310), accessed 2026-10-17,
   confidence: Low, tier: Low).

For the *sign-in button on the relying-party site* (the button that starts the redirect to the
IdP), Login.gov's partner UX guide is the most specific primary-source guidance found: use the
label "Sign in" or "Sign in with Login.gov"; place the global sign-in button "on the top right of
website headers"; if an app presents multiple sign-in options on its own page, "design sign-in
options that are equal in size. Stacked, solid-colored buttons work best," "uniform in width and
height," each "styled in a list with a different background color"
([Login.gov Developers — Sign-in and sign-out buttons](https://developers.login.gov/user-experience/sign-in-sign-out),
accessed 2026-10-17, confidence: High, tier: Primary). Google's "Continue with Google" branding
guidelines similarly prescribe exact button artwork and prohibit modified logos
([Google Identity — Branding guidelines](https://developers.google.com/identity/branding-guidelines),
cited via [UX Collective login guide](https://uxdesign.cc/building-better-logins-a-ux-and-accessibility-guide-for-developers-9bb356f0a132),
accessed 2026-10-17, confidence: Medium, tier: Established — guidelines page is primary but was
reached through the secondary article; the constraints quoted are consistent with Google's long-
standing published rules). Practical implication for Asmita's A1: if a tenant has enterprise
federation configured for the domain, HRD-on-Continue should take precedence over a wall of
buttons; the buttons are the *fallback* for domains without a configured IdP, matching Auth0's
HRD design in (a).

*Analysis*: for a **multi-tenant B2B/B2E** product like Asmita (vs a B2C app), the evidence
tilts toward (1) — password/identifier path and tenant-scoped SSO options first — because the
tenant's enterprise IdP (not consumer social) is the dominant federation mode, and because
provider-order debates (2) are driven by consumer conversion goals that do not apply to an
admin console. Consumer-social buttons are Low-confidence territory; do not treat any order as
"the" best practice.

## (e) "Remember me" and session-continue / destination preservation

**"Stay signed in" / KMSI.** Microsoft Entra's Keep-me-signed-in (KMSI) flow is the most-documented
pattern: the prompt "appears after a user successfully signs in" (not before), and answering Yes
sets a persistent authentication cookie; otherwise a non-persistent cookie "lasts for 24 hours or
until the browser is closed." Entra suppresses the prompt when risk is high, during consent flows,
for guests, or when a Conditional Access persistent-browser-session control is configured
([Microsoft Learn — Manage the 'Stay signed in?' prompt](https://learn.microsoft.com/en-us/entra/fundamentals/how-to-manage-stay-signed-in-prompt),
accessed 2026-10-17, confidence: High, tier: Primary). Hardening guidance takes the opposite
position: the CIS Microsoft 365 benchmark *recommends hiding* the option entirely, rationale:
"Allowing users to select this option presents risk, especially in the event that the user signs
into their account on a publicly accessible computer"
([Tenable — CIS M365 v3.0.0 E3 L2 5.1.2.5](https://www.tenable.com/audits/items/CIS_Microsoft_365_v3.0.0_E3_Level_2.audit:0ef9c8698566aec27f647c841fc6601b),
accessed 2026-10-17, confidence: Medium, tier: Established — benchmark text mirrored from CIS).
Meanwhile, Microsoft's *consumer* account sign-in removed the stay-signed-in prompt outright from
February 2025, defaulting to session-only sign-in with an explicit global sign-out option
([gHacks — Microsoft changes account sign-in system](https://www.ghacks.net/2025/01/22/microsoft-changes-account-sign-in-system-to-keep-users-logged-in-automatically),
accessed 2026-10-17, confidence: Low, tier: Low — secondary blog; treat the removal itself as
Medium pending primary confirmation), and Okta retains a "Keep me signed in" checkbox on the
*first* (identifier) step whose retention window is set by the global session policy, plus
"Stay signed in / Don't stay signed in" prompts for federated users returning from an IdP
([Okta Help — Sign-in flows](https://help.okta.com/oie/en-us/Content/Topics/identity-engine/policies/about-sign-in-flows.htm),
accessed 2026-10-17, confidence: High, tier: Primary).

```
Sources disagree: [Microsoft Entra docs + Okta docs] treat persistent sign-in as an opt-in user
prompt (post-success for Entra, checkbox for Okta); [CIS benchmark via Tenable] recommends
hiding the option for enterprise M365; [Microsoft consumer account flow (gHacks, Low tier)]
removed the prompt and made session-only the default.
Likely difference: threat model (shared devices, enterprise policy) vs consumer convenience;
Entra itself encodes the compromise by suppressing the prompt on high-risk/shared-device
sign-ins. For Asmita: make persistence opt-in, policy-capable per tenant, suppressed on
perceived shared/high-risk contexts; never silent.
```

NIST constrains this from the session side: session secrets used as bearer tokens "SHOULD NOT be
persistent," and "'remember my browser' features SHALL NOT be used instead of authentication
except as provided for reauthentication at AAL2… when the inactivity limit has been exceeded but
the time limit has not"
([NIST SP 800-63B-4 §5.1](https://pages.nist.gov/800-63-4/sp800-63b/session/), accessed
2026-10-17, confidence: High, tier: Primary). I.e., a "remember me" cookie may *short-circuit
re-auth within policy limits*; it may not replace authentication.

**Destination preservation (`next=` / returnTo).** The universal pattern is: capture the target
URL in the RP (cookie/session or OIDC `state`) before redirecting to the OP; on return, redirect
only to allowlisted URLs. Okta requires `redirect_uri` to exactly match a pre-registered
Sign-in Redirect URI and does not accept dynamic query parameters in registered redirect URIs
([Okta Support — Configure OIDC Sign-In Redirect URIs](https://support.okta.com/help/s/article/openid-connect-oidc-redirect-uri?language=en_US),
accessed 2026-10-17, confidence: High, tier: Primary). Auth0 documents the same allowlist rule for
callbacks and, for logout, a `returnTo` parameter that "only redirects to allow list URLs"
([Auth0 Docs — Redirect Users](https://auth0.com/docs/authenticate/login/redirect-users-after-login),
accessed 2026-10-17, confidence: High, tier: Primary;
[Auth0 Docs — Redirect Users with Alternative Logout](https://auth0.com/docs/authenticate/login/logout/redirect-users-after-logout),
accessed 2026-10-17, confidence: High, tier: Primary). OIDC's own session-management spec frames
the A16 problem: when the RP session expires and the OP session is still alive, the RP can obtain
a fresh assertion *without* re-prompting — the "silent re-auth" path — and if that fails with
`login_required`, the user experience is a hard redirect unless the RP preserves state
([OpenID Connect Session Management 1.0](https://openid.net/specs/openid-connect-session-1_0.html),
accessed 2026-10-17, confidence: High, tier: Primary;
real-world failure mode documented in
[mozilla-django-oidc issue #458](https://github.com/mozilla/mozilla-django-oidc/issues/458),
accessed 2026-10-17, confidence: Medium, tier: Low — library issue, but illustrates the "user
loses their page on session expiry" defect that A16 must avoid).

**A16 ("session-expired / continue") as a dedicated surface.** NIST sanctions an explicit UX here:
on either timeout, "the RP MAY alert the subscriber that the session is about to be terminated and
allow the subscriber to make the session active or reauthenticate as appropriate before the
session expires" ([NIST SP 800-63B-4 §5.2](https://pages.nist.gov/800-63-4/sp800-63b/session/),
accessed 2026-10-17, confidence: High, tier: Primary). ZITADEL ships dedicated copy for it —
"Your session has expired or requires re-authentication. Please sign in again." — as a named
`sessionExpired` string in its login locale
([zitadel en.json](https://github.com/zitadel/zitadel/blob/main/apps/login/locales/en.json),
accessed 2026-10-17, confidence: High, tier: Primary), and Quarkus users have requested exactly
this as a product feature (an app-specific "session expired" screen instead of abruptly landing
on the IdP login page), the issue noting this "is an important usability feature because normally
XHR or Fetch API requests would not trigger a redirect to the OIDC IdP login page"
([quarkusio/quarkus issue #40289](https://github.com/quarkusio/quarkus/issues/40289), accessed
2026-10-17, confidence: Medium, tier: Low — feature request, but the underlying UX gap is real).
Login.gov's new-UX preview promises "Same destination — You will still return to the government
agency or service you were trying to access after signing in or verifying your identity,"
confirming destination-preservation is treated as a user-facing promise, not just plumbing
([Login.gov — Preview the New Login.gov Experience](https://login.gov/new-user-interface),
accessed 2026-10-17, confidence: High, tier: Primary).

*Analysis for A16*: the converging shape is — interstitial page (not an abrupt bounce to A1)
that names the cause ("your session expired"), keeps the original destination visible or
implicit, and offers one primary action ("Sign in to continue") that carries the preserved
`next` through A1→A2→callback with an allowlist check; a secondary "Return to home" escape.

## (f) Rate-limit / lockout / generic-error messaging (anti-enumeration)

OWASP's rule is unambiguous: on login (and password reset and recovery), "an application must
respond with a generic error message regardless of whether: the user ID or password was incorrect;
the account does not exist; the account is locked or disabled," and the correct login example is
"Login failed; Invalid user ID or password." It also flags the *timing* channel ("the processing
time can be significantly different… allowing an attacker to mount a time-based attack") and the
HTTP-status channel ("It may respond with a 200 for a positive result and a 403 for a negative
result… the HTTP response code may leak information"), and it acknowledges the UX cost: "A
legitimate user might feel confused with the generic messages"
([OWASP — Authentication Cheat Sheet, Authentication and Error Messages](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html#authentication-and-error-messages),
accessed 2026-10-17, confidence: High, tier: Established). ASVS 5.0 encodes the same as
requirement 6.3.8 (Level 3): "Verify that valid users cannot be deduced from failed
authentication challenges, such as by basing on error messages, HTTP response codes, or different
response times. Registration and forgot password functionality must also have this protection"
([ASVS 5.0 V6](https://github.com/OWASP/ASVS/blob/v5.0.0/5.0/en/0x15-V6-Authentication.md),
accessed 2026-10-17, confidence: High, tier: Primary).

Providers implement this in their default copy. Keycloak's base theme ships
`invalidUserMessage=Invalid username or password.` and, in an explicitly commented decision,
makes disabled-account messages *deliberately identical* to invalid-credential messages so "by
default, it is not possible to recognize the reason of failed authentication is temporarily
disabled account" (`accountTemporarilyDisabledMessage`/`accountPermanentlyDisabledMessage` are
the same string)
([Keycloak messages_en.properties](https://github.com/keycloak/keycloak/blob/master/themes/src/main/resources/theme/base/login/messages/messages_en.properties),
accessed 2026-10-17, confidence: High, tier: Primary). Note the residual leak: a Keycloak forum
thread documents enumeration via *error placement* (message rendered next to the username field
for unknown users vs next to the password field for wrong-password), showing that generic copy
alone is insufficient — field-level `aria-invalid`/error anchoring is itself a channel
([Keycloak forum — Possible user enumeration in default username-password form](https://forum.keycloak.org/t/possible-user-enumeration-in-default-username-password-form/29430),
accessed 2026-10-17, confidence: Medium, tier: Low — forum; consistent with OWASP's discrepancy-
factor framing, so usable as supporting evidence).

**Identifier-first changes the enumeration calculus — flagged trade-off.** Ory Kratos documents
that "by default, Ory does not prevent account enumeration in the identifier first authentication
flow. This improves user experience as the user quickly knows if they have an account with the
chosen identifier (email / username) or not," with an opt-in `security.account_enumeration.
mitigate: true` switch for tenants that need the OWASP behavior
([Ory Docs — Identifier first authentication, Account enumeration mitigation](https://www.ory.com/docs/identities/sign-in/identifier-first-authentication),
accessed 2026-10-17, confidence: High, tier: Primary). Auth0 shows the same tension from the
passwordless side (disable-signups → enumeration risk, section (c)).

```
Sources disagree: [OWASP cheat sheet + ASVS 6.3.8] require that valid users not be deducible
from any observable difference (message, status, timing) at Level 3; [Ory Kratos default config]
deliberately reveals account existence in identifier-first flows for UX, mitigation optional.
Likely difference: risk appetite by product segment (B2C conversion vs B2B/compliance);
ASVS Level 3 is the government/enterprise bar Asmita's compliance story (M6.1) will be measured
against.
Using: default Asmita A1/A2 to OWASP-conformant behavior (uniform error, uniform timing,
uniform status, no field-level placement leak), with the identifier-first "user exists" signal
accepted only on step 2 *shape* differences that tenant policy cannot fully hide (an enterprise
domain must redirect somewhere) — and document that residual signal in the threat model.
```

**Rate limiting / lockout.** NIST SP 800-63B-4 §3.2.2: verifiers "SHALL limit consecutive failed
authentication attempts using a specific authenticator on a single subscriber account to no more
than 100 by disabling that authenticator," with the 100 cap described as "an upper bound" that
agencies MAY lower, and anti-lockout techniques listed (bot challenges, increasing waits "e.g.,
30 seconds up to an hour," risk-based/adaptive signals); on success the verifier "SHOULD disregard
any previous failed attempts"
([NIST SP 800-63B-4 §3.2.2 Rate Limiting (Throttling)](https://pages.nist.gov/800-63-4/sp800-63b/authenticators/),
accessed 2026-10-17, confidence: High, tier: Primary). OWASP adds the account-lockout DoS caution
("care must be taken to prevent it from being used to cause a denial of service by locking out
other users' accounts. One way… allow the use of the forgotten password functionality… even if
the account is locked out"), suggests exponential lockout durations, and prefers CAPTCHA *after*
a few failures rather than from the first attempt ("may be more user-friendly")
([OWASP — Authentication Cheat Sheet, Login Throttling / Account Lockout / CAPTCHA](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html#protect-against-automated-attacks),
accessed 2026-10-17, confidence: High, tier: Established). Keycloak's brute-force detection
("Max login failures") surfaces as the *same* generic invalid-credentials message on the login
form ([keycloak/keycloak issue #19928](https://github.com/keycloak/keycloak/issues/19928),
accessed 2026-10-17, confidence: Medium, tier: Low — issue tracker; the message string itself is
Primary evidence, above). UI implication: the A2 error state must have a designed "too many
attempts" variant that still avoids confirming account existence (e.g., generic copy + optional
CAPTCHA + recovery link), and rate-limit state should be per-account *and* per-IP, never
per-IP-only.

## (g) NIST SP 800-63-4 / OWASP / CISA checklist for the sign-in surface

The user-facing mandates that constrain Asmita's A1/A2 wireframes (all from NIST SP 800-63B-4
final, July 2025, unless noted —
[NIST SP 800-63B-4 §3.1.1.2 Password Verifiers](https://pages.nist.gov/800-63-4/sp800-63b/authenticators/),
accessed 2026-10-17, confidence: High, tier: Primary;
publication record confirmed at
[CSRC SP 800-63B-4 final](https://csrc.nist.gov/pubs/sp/800/63/b/4/final), accessed 2026-10-17,
confidence: High, tier: Primary):

1. **Paste and password managers**: "Verifiers SHALL allow the use of password managers and
   autofill functionality. Verifiers SHOULD permit claimants to use the 'paste' function when
   entering a password." OWASP repeats this ("Allow usage of **all** characters including unicode
   and whitespace. There should be no password composition rules") and Auth0's Universal Login
   docs add that "turning off password autocompletion does not increase security" and that login
   pages set `autocomplete="current-password"` while signup/reset set `"new-password"`
   ([Auth0 — Universal Login Experience](https://auth0.com/docs/authenticate/login/auth0-universal-login/universal-login-vs-classic-login/universal-experience),
   accessed 2026-10-17, confidence: High, tier: Primary). CISA's consumer/enterprise materials
   push password managers ("Use a password manager to store all passwords," Mobile Communications
   Best Practices Guidance, 2024-12 / v2 2025-11) and CISA's business essentials page recommends
   company-wide password managers
   ([CISA — Four Cybersecurity Essentials](https://www.cisa.gov/resources-tools/resources/four-cybersecurity-essentials-businesses),
   accessed 2026-10-17, confidence: High, tier: Primary; CISA mobile-guidance citation relayed
   via [JSSEC column](https://www.jssec.org/column/20251226.html), accessed 2026-10-17,
   confidence: Medium, tier: Low — secondary, Japanese-language summary; the NIST half of the
   claim is Primary-verified above). CIS's Password Policy Guide independently: "Allow Paste…
   Yes, only to facilitate Password Manager usage"
   ([CIS Password Policy Guide PDF](https://media.anderscpa.com/prod/uploads/2021/09/CIS_Password_Policy_Guide_2020_0723.pdf),
   accessed 2026-10-17, confidence: Medium, tier: Established).
2. **No composition rules, no periodic rotation**: "SHALL NOT impose other composition rules
   (e.g., requiring mixtures of different character types)"; "SHALL NOT require subscribers to
   change passwords periodically. However, verifiers SHALL force a change if there is evidence
   that the authenticator has been compromised." Blocklist checking against breached/common/
   context-specific passwords IS required, with "the reason for rejection" given to the user.
   OWASP mirrors both (rotate "when a password leak occurs… Avoid requiring periodic password
   changes") — corroborated by [Schneier on Security](https://www.schneier.com/blog/archives/2024/09/nist-recommends-some-common-sense-password-rules.html)
   (accessed 2026-10-17, confidence: High, tier: Established) and
   [Ars Technica](https://arstechnica.com/security/2024/09/nist-proposes-barring-some-of-the-most-nonsensical-password-rules)
   (accessed 2026-10-17, confidence: High, tier: Established) on the 2024 draft that became the
   2025 final.
3. **Length**: single-factor passwords SHALL be ≥15 characters; ≥8 when used only with MFA;
   verifiers SHOULD accept ≥64 characters; Unicode SHOULD be accepted with NFC normalization;
   verifiers SHALL request and verify the *entire* password (no truncation), SHALL NOT allow
   password hints, SHALL NOT prompt for knowledge-based authentication ("security questions").
   OWASP ASVS and the cheat sheet adopt the same 15/8/64 numbers.
4. **Show-password affordance**: NIST SHOULDs "an option to display the password — rather than
   a series of dots or asterisks — while it is entered"; Login.gov's live page ships a
   "Show password" control
   ([secure.login.gov](https://secure.login.gov/), accessed 2026-10-17, confidence: High, tier:
   Primary), and Keycloak's base locale includes the same pattern in account flows.
5. **Rate limiting** as in (f). **Sessions** as in (e). **Out-of-band/email** as in (c).

*Design-side a11y note (adjacent, labeled)*: Login.gov's 2026 redesign emphasizes "larger buttons
and text, stronger color contrast, and clearer visual hierarchy" and a progress indicator for
multi-step identity verification ([Login.gov new-user-interface](https://login.gov/new-user-interface),
accessed 2026-10-17, confidence: High, tier: Primary) — relevant precedent for making a
two-step (identifier → credential) flow feel progressive rather than broken, which is the core
A1→A2 presentation risk. Keycloak's `aria-live="polite"` error span and `aria-invalid` on inputs
in its base theme are a concrete accessible-error-pattern reference
([Keycloak login.ftl](https://github.com/keycloak/keycloak/blob/main/themes/src/main/resources/theme/base/login/login.ftl),
accessed 2026-10-17, confidence: High, tier: Primary).

## Adjacent findings (labeled — outside the seven goals but material to A1/A2/A16)

- **Passkey conditional-UI on the identifier field.** Both FIDO Alliance (above) and Keycloak
  (`autocomplete="${enableWebAuthnConditionalUI?'username webauthn':'username'}"`) show that the
  A1 identifier input should carry `autocomplete="username webauthn"` when passkeys exist, so
  the browser/password-manager passkey prompt appears *on the first screen* without a separate
  button. Sources: FIDO Alliance PDF + Keycloak login.ftl (both High, tier Primary/Established
  as tagged above). Feeds M2.3.
- **OTP code entry UX specifics.** Auth0: only newest OTP valid, 3 failed attempts max, default
  3-minute expiry, longer expiry ⇒ longer code. Okta: 6-digit OTP, default 5-minute lifetime,
  "best practice is 10 minutes or less." NIST: OOB authentication "SHALL be considered invalid
  unless completed within 10 minutes"; secrets ≥6 decimal digits; generating a new secret SHALL
  NOT reset the failed-attempt counter. ASVS 6.5.5: OOB max lifetime 10 minutes, TOTP 30
  seconds. Sources as cited in (c) and (g).
- **"No account? Register" linkage.** Keycloak's login layout shows registration info "if
  realm.registrationAllowed"; ZITADEL's loginname page shows a "Register new user" link when
  `allowRegister` is true. The sign-in page is the de-facto registration entry point in every
  reference implementation; A1 should reserve the slot even if M2.5 registration ships later.
  Sources: Keycloak login.ftl + ZITADEL en.json (High, Primary).
- **Google's sign-in UI** (email → "Next" → password, single centered card, no social buttons on
  the primary Google accounts page) is referenced as the canonical identifier-first example by
  Auth0's own docs (section (a)); no separate fetch of Google's account sign-in HTML was
  performed — treat the *flow shape* as High (Auth0 citing it) and any pixel-level detail as
  not researched here.

## Conflicts and gaps (consolidated)

> **Conflicts flagged:**
> 1. **Email OTP as primary auth** — vendors (Auth0/Okta) vs NIST 800-63B-4 §3.1.3 + ASVS 6.3.6
>    (see section (c) blockquote).
> 2. **Account-existence disclosure in identifier-first flows** — Ory default (UX-first) vs
>    OWASP/ASVS 6.3.8 (see section (f) blockquote).
> 3. **"Stay signed in" prominence** — Entra/Okta opt-in prompt vs CIS "hide it" vs Microsoft
>    consumer removal (see section (e) blockquote).
> 4. **Social-button vertical order** — no reputable consensus; only Low-tier sources; treat as
>    a tenant-priority decision, not evidence-based (section (d)).
>
> **Gaps (no sources found / not fetched):**
> - No empirical (peer-reviewed or NN/g) study on social/SSO button placement above vs below
>   the credential form was found in this pass — "No sources found for controlled-UX evidence
>   on social-button order."
> - No primary Microsoft page describing the Feb-2025 consumer stay-signed-in removal was
>   fetched (only gHacks, Low tier) — flagged Low.
> - CISA's sign-in-page-specific UX guidance beyond MFA hierarchy/password-manager push was not
>   found — "No sources found for CISA sign-in page layout guidance."
> - Login.gov's exact error copy for invalid credentials and for rate limiting was not captured
>   (page fetch returned the form, not the failure states); A16/A2 copy should not be attributed
>   to Login.gov without a further fetch of its failure pages.

## Implications for Asmita pages A1 / A2 / A16 (analysis, for the synthesizer)

Sourced facts above imply, for Asmita's server-rendered HTMX auth stack (analysis — not a
vendor quote): A1 = single identifier field ("Email or username" per tenant policy), submit
label "Continue," passkey conditional-UI autofill on the field, tenant SSO options under an
"or sign in with" divider, "Register" link slot, no password field; A2 = policy-selected
credential step (password with paste/autofill/show-password and blocklist-rejection reason |
passkey challenge | OTP entry ≤10-min window | federated redirect), generic uniform error with
no field-placement or timing/status leak, throttle state with CAPTCHA-after-failures option;
A16 = named interstitial ("Your session has expired…"), preserved allowlisted destination
carried through re-auth, optional pre-expiry warning per NIST §5.2, no abrupt bounce. Per-tenant
knobs: identifier style (email-only vs username-or-email), enumeration mitigation on/off
(Ory-style, default off only if tenant accepts the risk), email-OTP as fallback-only and never
AAL2-single-factor, persistent-session prompt opt-in and policy-capped.
