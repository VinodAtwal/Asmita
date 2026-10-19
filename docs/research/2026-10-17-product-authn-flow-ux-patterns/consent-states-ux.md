# Consent screen (A5) + auth error / empty / loading / session-expired states (A15, A16)

**Axis of:** `2026-10-17-product-authn-flow-ux-patterns` — grounding UX.2 auth-flow wireframes for
Asmita's custom OIDC OP: consent screen (A5), authorization-error page (A15), "session expired,
continue" page (A16).

**Access date for every citation below:** 2026-10-17. **Scope:** Global, current as of 2026.

**Tier key:** **Primary** = specs, official product docs, government design systems ·
**Established** = editorially-produced publications and vendor engineering blogs ·
**Low** = single-author blogs, library docs, code repositories, forums — **every Low-tier source is
flagged inline as `tier: Low` and must not carry a critical claim on its own.**

**Reading convention:** attributed statements are sourced facts; anything inferred for Asmita is
marked **Analysis**. Bullets appear only where the underlying source is itself an enumeration.

---

## Why this axis matters (problem statement)

Asmita is building its own OIDC OP (D016, M2.1). That means Asmita — not Auth0 or Google — owns the
consent screen, the authorization-error page and the expired-session continuation page. All three
are simultaneously a **security surface** (an open redirect here leaks authorization codes;
over-broad copy manufactures consent), a **spec surface** (OIDC Core and RFC 6749 dictate what may
be rendered or redirected and what may not), and an **accessibility surface** (WCAG 2.2 AA applies
directly to error identification, status announcements, focus and timing). Findings are organised
by research goal (a)–(f).

---

## (a) Consent screen patterns — what a custom consent screen (A5) must show

### A1. The spec floor: consent is a first-class, user-facing authorization decision

OIDC Core does not prescribe a consent-screen layout, but it makes consent a named step in the flow:
section 3.1.2.4 is titled "Authorization Server Obtains End-User Consent/Authorization", and the
`prompt` value `consent` means "the Authorization Server SHOULD prompt the End-User for consent
before returning information to the Client" [OpenID Connect Core 1.0 errata set 2](https://openid.net/specs/openid-connect-core-1_0.html)
(accessed 2026-10-17, confidence: High, tier: Primary). On the wire, refusal is a *successful*
protocol response carrying an error: RFC 6749 §4.1.2.1 defines `access_denied` as "The resource
owner or authorization server denied the request" and gives the canonical example
`Location: https://client.example.com/cb?error=access_denied&state=xyz`
[RFC 6749](https://www.rfc-editor.org/rfc/rfc6749.html) (accessed 2026-10-17, confidence: High,
tier: Primary).

**Analysis:** A5 therefore has exactly two terminal outcomes — grant and refusal — and both are
redirects, not page ends. The refusal must not be styled as a system failure.

### A2. Required content: client identity, grouped plain-language scopes, Allow/Deny

**Client/app identity and publisher.** Microsoft is the most explicit about the anatomy of a consent
prompt: "The key details of a consent prompt are the list of permissions the application requires
and the publisher information", and its element table describes a title that reads "Permissions
requested" in the user-consent flow versus an admin-consent title with an extra line "Accept for
your organization", followed by the permissions list
[Microsoft — Overview of permissions and consent](https://learn.microsoft.com/en-us/entra/identity-platform/permissions-consent-overview)
(accessed 2026-10-17, confidence: High, tier: Primary). The same Microsoft element table tells
developers that users "should always evaluate the types of permissions being requested" and that
"it's best to request access to the permissions with the least privilege"
[Microsoft — Consent experience for applications in Entra ID](https://learn.microsoft.com/en-us/entra/identity-platform/application-consent-experience)
(accessed 2026-10-17, confidence: High, tier: Primary). Google's consent-screen configuration
requires an app name, optional logo, home page, terms and privacy policy, and states that "brand
information must accurately represent the identity of your app", displayed "on the grant screen,
when they review their existing grants"
[Google — Comply with OAuth 2.0 policies](https://developers.google.com/identity/protocols/oauth2/production-readiness/policy-compliance)
(accessed 2026-10-17, confidence: High, tier: Primary).

**Scope grouping and plain language.** Auth0 provides the most directly transferable rendering rule
for a custom consent page. By default "the consent page uses scope names to prompt for the user's
consent"; Auth0 recommends defining scopes as `action:resource_name` so the generated line reads
naturally — `read:posts` + `write:posts` renders as **"Posts: read and write your posts"** — because
"the consent page groups scopes for the same API and displays all actions in a single line"
[Auth0 — User consent and third-party applications](https://auth0.com/docs/get-started/applications/third-party-applications/user-consent-and-third-party-applications)
(accessed 2026-10-17, confidence: High, tier: Primary). A tenant flag,
`use_scope_descriptions_for_consent=true`, switches the same screen to render each scope's authored
description instead ("Be able to read your email messages", "Write messages")
[Auth0 — Customize consent prompts](https://auth0.com/docs/customize/login-pages/customize-consent-prompts)
(accessed 2026-10-17, confidence: High, tier: Primary). Auth0's own editorial blog frames the
trade-off: "two separate lines with distinct and full descriptions give users a clearer picture of
what they're granting", whereas a collapsed line fails when "your scopes carry meaningfully
different implications… or you're building for regulated contexts"
[Auth0 — The Art of Consent Management in the OAuth World](https://auth0.com/blog/the-art-of-user-consent-management-oauth/)
(accessed 2026-10-17, confidence: Medium, tier: Established — vendor editorial blog).

**Analysis for A5:** adopt Auth0's grouping as the default (one row per resource, actions
concatenated), with a per-scope description line where blast radius differs materially inside a
group (e.g. `directory:users.write` beside `directory:users.read`). This only works mechanically if
Asmita's scope taxonomy itself is `action:resource` shaped — a scope-naming decision that should be
recorded alongside the wireframe.

**Allow / Deny.** Auth0's current consent-screen SDK exposes precisely two terminal methods:
`accept()` — "submits the user's consent and grants the requested permissions" — and `deny()` —
"denies the consent request and revokes the requested permissions from the application"
[Auth0 ACUL React SDK — consent screen](https://auth0.com/docs/libraries/acul/react-sdk/API-Reference/Screens/consent)
(accessed 2026-10-17, confidence: High, tier: Primary). Microsoft's admin-consent prompt adds a
"Accept for your organization" checkbox that is "defaulted to off", visible only to admins at or
above Privileged Role Administrator
[Microsoft — Consent experience](https://learn.microsoft.com/en-us/entra/identity-platform/application-consent-experience)
(accessed 2026-10-17, confidence: High, tier: Primary). Okta's end-user verb is **"Allow"** — but my
only retrieval of that UI string is a third-party vendor walkthrough
[TrueFoundry — Okta MCP OAuth](https://www.truefoundry.com/docs/ai-gateway/mcp/mcp-server-oauth-okta)
(accessed 2026-10-17, confidence: Low, tier: **Low** — flagged; corroboration weak).

**Analysis:** primary button = "Allow"/"Continue"; "Deny"/"Cancel" must be a clearly visible
secondary control, never a bare "×". The protocol needs a deliberate refusal path (it becomes
`access_denied`), and a hidden deny turns a choice into coercion.

**Trust cues.** Google's app-state table is unusually concrete about trust mechanics: an
**unverified** published external app has "app's name and logo… not displayed on the consent
screen", and for sensitive/restricted scopes users "will see an unverified app warning screen";
a **verified** app shows "App name, logo, and scopes… without warnings"
[Google — OAuth app state overview](https://developers.google.com/identity/protocols/oauth2/production-readiness/overview)
(accessed 2026-10-17, confidence: High, tier: Primary). That independently supports the rule
"withhold `logo_uri` until the publisher is verified". **Adjacent (flagged):** a 2026 vendor
write-up additionally argues for showing the signed-in user's email with an account-switch
affordance, presenting the **redirect destination domain-first**, labelling unknown publishers
("An app calling itself 'Claude Code' wants permission to access your account"), refusing logos for
unknown publishers, and re-prompting consent when scopes increase
[PropelAuth — How to Build a Good Consent Screen for OAuth and MCP](https://www.propelauth.com/post/good-consent-screen-for-oauth-and-mcp)
(accessed 2026-10-17, confidence: Low, tier: **Low** — single-vendor blog, flagged; design
inspiration only, not a standard).

### A3. Least-privilege and scope-wording guidance (four vendors converge)

Google: "You must request scopes that require the least amount of access to user data necessary to
provide that functionality… an app that only reads data must not request access to read, write, and
delete content when a more narrow scope is available"
[Google — Sensitive scope verification](https://developers.google.com/identity/protocols/oauth2/production-readiness/sensitive-scope-verification)
(accessed 2026-10-17, confidence: High, tier: Primary), and "users are more likely to grant consent
to apps with limited and clearly defined scopes"
[Google — Configure the OAuth consent screen and choose scopes](https://developers.google.com/workspace/guides/configure-oauth-consent)
(accessed 2026-10-17, confidence: High, tier: Primary). Auth0 makes the same point as a
convertibility argument: "users are more likely to grant access for limited, clearly specified
scopes", and when designing custom scopes "consider what levels of granular access applications may
need"
[Auth0 — Scopes](https://auth0.com/docs/get-started/apis/scopes) (accessed 2026-10-17, confidence:
High, tier: Primary). Microsoft turns least-privilege into a *presentation* requirement: every scope
carries separate **"Admin consent display name / description"** and **"User consent display name /
description"** strings, because "Scopes also appear on the consent window that's presented to users
of your app"
[Microsoft — Expose scopes in a protected web API](https://learn.microsoft.com/en-us/entra/identity-platform/scenario-protected-web-api-expose-scopes)
(accessed 2026-10-17, confidence: High, tier: Primary). Microsoft also documents how the standard
OIDC scopes actually render to humans: `openid` appears as **"Sign you in"** and `offline_access` as
**"Maintain access to data you have given it access to"** — and notes these "will not always appear
in separate lines in a consent prompt"
[Microsoft — Scopes and permissions in the Microsoft identity platform](https://learn.microsoft.com/en-us/entra/identity-platform/scopes-oidc)
(accessed 2026-10-17, confidence: High, tier: Primary).

**Adjacent:** Auth0's blog argues scopes are "inherently coarse" — "`email` tells a user this app
wants your email address, but it doesn't say whether the app wants to read your inbox, send messages
on your behalf, or just confirm your email" — and recommends `read:contacts` over `contacts`,
`calendar:events:read` over `calendar`, and requesting access *in context* ("Ask for calendar access
when the user is about to use the calendar feature, not during initial signup")
[Auth0 blog](https://auth0.com/blog/the-art-of-user-consent-management-oauth/) (accessed 2026-10-17,
confidence: Medium, tier: Established).

**Analysis:** A5 should carry two authored strings per scope — user-facing and admin-facing —
mirroring Microsoft's split, and Asmita's scope taxonomy should be `action:resource` shaped so
grouping is a string operation rather than a judgement call.

### A4. Per-scope down-select (checkboxes) — weak evidence

**No Primary source found that mandates per-scope checkboxes on the consent screen.** Auth0's
built-in prompt grants or denies the whole request (`accept`/`deny` take no scope argument); the
per-scope granularity Auth0 documents is downstream — "users can edit granted scopes (both during
initial consent and sometimes after…), thereby granting an app less access than it requested", and
"as an application developer, you should be aware of this possibility and handle these cases… warn
the user that they will see reduced functionality"
[Auth0 — Scopes](https://auth0.com/docs/get-started/apis/scopes) (accessed 2026-10-17, confidence:
High, tier: Primary). The checkbox pattern (required scopes locked checked, disallowed scopes
visible-but-disabled, token must carry only what was checked) comes solely from a Low-tier vendor
blog [PropelAuth](https://www.propelauth.com/post/good-consent-screen-for-oauth-and-mcp) (accessed
2026-10-17, confidence: Low, tier: **Low** — flagged).

**Analysis:** per-scope down-select is protocol-legal (a server may return fewer scopes than
requested, and Auth0 documents that downscoped grants already happen) but it is not an
industry-standard control, and it creates a hard contract obligation — the issued token's `scope`
must equal exactly what remained checked. Recommend **deferring it from the A5 initial wireframe**
and surfacing it to the user as an explicit option rather than deciding silently.

---

## (b) OIDC `prompt` / `max_age` handling — the spec behaviours that force A15/A16 to exist

### B1. `prompt` and `max_age` semantics

OIDC Core §3.1.2.1 defines `prompt` values `none`, `login`, `consent`, `select_account` (and space-delimited combinations), with these normative rules: `none` "MUST NOT cause the display of any user interface"; the OP **MUST** return an error (`login_required`, `consent_required`, or `account_selection_required`) "if the End-User is not already authenticated"; `login` "MUST cause the OP to prompt the End-User for reauthentication", `consent` "MUST prompt for consent", and `select_account` "MUST cause the OP to prompt the End-User to select a cached account"; more than one value requires **all** to be satisfied. §3.1.2.1 also defines `max_age`: if it "is present and non-zero" and the elapsed since authentication exceeds it, "the OP MUST attempt to actively reauthenticate" — and a value of `0` is equivalent to `prompt=login`
[OpenID Connect Core 1.0 errata set 2](https://openid.net/specs/openid-connect-core-1_0.html) (accessed 2026-10-17, confidence: High, tier: Primary). The same semantics are restated in the ITU-T/ISO text of the OIDC Core profile and in the plain-text spec archive
[ITU-T X.1285 / ISO/IEC 26131:2024](https://www.itu.int/rec/T-REC-X.1285) (accessed 2026-10-17, confidence: High, tier: Primary), [openid.net .txt archive](https://openid.net/specs/openid-connect-core-1_0.txt) (accessed 2026-10-17, confidence: High, tier: Primary). Library authors mirror this exactly — Nimbus's `OIDCError` documents `LOGIN_REQUIRED`, `CONSENT_REQUIRED`, `ACCOUNT_SELECTION_REQUIRED` and `UNMET_AUTHENTICATION_REQUIREMENTS` as the errors "that can be returned when `prompt=none` is used" [Nimbus JOSE+JWT javadoc, `OIDCError`](https://www.javadoc.io/doc/com.nimbusds/oauth2-oidc-sdk/latest/com/nimbusds/openid/sdk/auth/OIDCError.html) (accessed 2026-10-17, confidence: Medium, tier: Low — library javadoc, flagged), and the Rust `openidconnect` crate mirrors the same `AuthErrorResponseType` variants plus `LoginRequired` and `ConsentRequired` [openidconnect crate docs](https://docs.rs/openidconnect/latest/openidconnect/enum.AuthErrorResponseType.html) (accessed 2026-10-17, confidence: Medium, tier: Low — library docs, flagged).

**Analysis:** `prompt=none` is the single most important constraint on Asmita's error design. When a client (e.g. an iframe, an SPAs silent-renew call, a CLI) asks for `prompt=none` and the user is not authenticated or has not consented, the OP **must not render A5, A15 or A16 at all** — it must return an immediate error redirect to the client's `redirect_uri`. Every interactive page in Asmita is therefore unreachable in the `prompt=none` path; the OP must branch *before* any UI. A16 ("session expired, continue") is likewise the *interactive* counterpart of `prompt=none`'s `login_required` error: same underlying condition (session too old, per `max_age`), two presentation modes depending on whether interaction is permitted.

### B2. Error codes on the wire (authorization endpoint)

RFC 6749 §4.1.2.1 is the base inventory the OP returns to the client when the redirect happens: `invalid_request`, `unauthorized_client`, `access_denied`, `unsupported_response_type`, `invalid_scope`, `server_error`, `temporarily_unavailable`, plus the rules "The authorization server SHOULD NOT redirect the request to a invalid or untrusted redirect_uri" and "`error_description` … intended for the **client developer**, not the end user" (emphasis added), and "`error_uri` … to identify a human-readable web page with information about the error". When `redirect_uri` itself is the problem, "the authorization server informs the resource owner by redirecting to the authorization server itself as described in §4.1.2.1"
[RFC 6749](https://www.rfc-editor.org/rfc/rfc6749.html) (accessed 2026-10-17, confidence: High, tier: Primary). OIDC Core §3.1.2.6 adds the OP-interaction errors (`login_required`, `consent_required`, `account_selection_required`, `interaction_required`, `unmet_authentication_requirements`) and requires that "`error`" be returned in the fragment for implicit/hybrid and in the query for code flow when the error occurs at the endpoint itself
[OpenID Connect Core 1.0 errata set 2](https://openid.net/specs/openid-connect-core-1_0.html) (accessed 2026-10-17, confidence: High, tier: Primary). The IANA registry of OAuth error codes (`invalid_target`, `invalid_request_uri`, `invalid_request_object`, `request_not_supported`, `request_uri_not_supported`, `registration_not_supported`) is the authoritative extension point for any error Asmita's own extension endpoints need
[IANA OAuth Parameters registry](https://www.iana.org/assignments/oauth-parameters/oauth-parameters.xhtml#error) (accessed 2026-10-17, confidence: High, tier: Primary).

**Analysis:** the `error_description`/`error_uri` fields are developer-facing. They belong in a collapsible "Details for the application developer" block on A15 (or in the `error_uri` link), never as the headline message the user reads.

### B3. How this shapes A5's `prompt=consent` and `max_age` re-auth

When `prompt=consent` arrives, A5 must render even if the grant already exists (OIDC Core says the OP "MUST prompt for consent"), but the grant may be **pre-filled** from the stored grant so the user is confirming rather than deciding from scratch. When `max_age` elapses, the OP "MUST attempt to actively reauthenticate" — the standard path into A16's login continuation. Auth0's `prompt=consent` flag ("force the user to re-consent regardless of previous grants") is documented as the operational knob
[Auth0 — Customize consent prompts](https://auth0.com/docs/customize/login-pages/customize-consent-prompts) (accessed 2026-10-17, confidence: High, tier: Primary).

**Analysis (interaction matrix for A5/A15/A16):**

| Condition | `prompt=none` | Interactive (default) |
| --- | --- | --- |
| Not authenticated, `max_age` elapsed | Error redirect `login_required` | A16 → login → resume authorize |
| Authenticated, no grant | Error redirect `consent_required` | **A5 consent** |
| Authenticated, grant exists | Silent success | A5 pre-filled (or silent success unless `prompt=consent`) |
| `redirect_uri` untrusted/invalid | **No redirect** — A15 renders (error to resource owner) | Same |
| Deny at A5 | Redirect `access_denied` | Same |

---

## (c) Safe error copy for A15 (authorization-error page)

### C1. Generic messages, no system internals — OWASP

"Ensure error messages … are generic in nature and do not reveal the type of authentication or authorization mechanism being used… [or] information about the back-end system." OWASP also warns against "leaking details about the database or internal state", overly descriptive stack traces, and — relevant to a shared login page — "revealing the validity of a username or password through error messages on login screens"
[OWASP — Authentication Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html) (accessed 2026-10-17, confidence: High, tier: Primary). The OWASP WSTG's lock-out section prescribes 3–5 attempts before locking with a 5–30-minute timeout
[OWASP — Testing for Weak Lock Out Mechanism (WSTG-ATHN-04)](https://owasp.org/www-project-web-security-testing-guide/latest/4-Web_Application_Security_Testing/04-Authentication_Testing/04-Testing_for_Weak_Lock_Out_Mechanism) (accessed 2026-10-17, confidence: High, tier: Primary). A real-world *anti*-example: Auth0's own support article exposes raw server strings (`Too Many Attempts. You are only allowed 10 login attempts per hour and per user.`; `lockout message: user.blocked: Client is not authorized` … `error.message: You are exceeded the … limit for user account.`) — precisely the internal detail OWASP forbids
[Auth0 Support — Login Attempts Limit](https://support.auth0.com/questions/login-attempts-limit) (accessed 2026-10-17, confidence: Medium, tier: Low — community/support thread, flagged).

### C2. `access_denied` is a normal outcome, not a system error — (conflict found)

Two conflicting styles exist in production code:

- **Neutral-warning (recommended):** Basecamp's CLI styles the deny case in amber with the copy "You **declined** to authorize the CLI." and treats `denied` distinctly from `invalid_grant`: "We only treat `denied` as a warning … since that is an explicit user choice, rather than a failure" — with the explicit comment that a red warning "looks scary, but it's not really an error" and the refusal is a deliberate user action
  [basecamp-cli commit 16ff98a](https://github.com/basecamp/basecamp-cli/commit/16ff98a3bd10e700148bd72588a493625f3058f7) (accessed 2026-10-17, confidence: Medium, tier: Low — single repo commit, flagged).
- **Red-error:** the `zudoku` OAuth error page renders all authorization errors, including user denial, as a red `<h1>Authorization Error</h1>` with "Please return to the application and try again"
  [zudoku — OAuth Error Page](https://zudoku.dev/docs/oauth-error-page) (accessed 2026-10-17, confidence: Medium, tier: Low — library docs, flagged).

**Analysis (conflict flagged):** Auth0's *product* consent page likewise offers "Cancel" / "Accept", and the RFC treats `access_denied` as an ordinary protocol outcome. Recommend the neutral treatment for A5's deny result and for A15's `access_denied` case: amber/neutral tone, copy along the lines of "Access was not granted. Nothing was changed. Return to *{client name}* to continue." Reserving red exclusively for genuine faults (invalid client, server error, untrusted redirect) keeps the color signal honest and avoids alarming a user who simply pressed Cancel.

### C3. What the user actually sees, and where — RFC 6749's redirect rule

When the error can be safely attributed to the client, RFC 6749 requires the OP to send the user back with the error in the query string (§4.1.2.1). When it cannot — most importantly an invalid `redirect_uri` — the OP must **not** redirect and instead "inform the resource owner by redirecting to the authorization server itself". This is the one case where A15 renders **without** a pending client redirect: the page is the terminal state. Microsoft's equivalent guidance for the SPA/redirect path is that when an error occurs, "the Microsoft identity platform returns an error code to the redirect URI", and the app must not treat every redirect as a successful code
[Microsoft — Handle errors from the Microsoft identity platform endpoint](https://learn.microsoft.com/en-us/entra/identity-platform/reference-error-codes) (accessed 2026-10-17, confidence: High, tier: Primary).

**Analysis:** A15 therefore has two modes that should be designed as one page with two states:
1. **Attributable error** (client sent a valid `redirect_uri`): headline human copy + a "Return to *{client}* (opens new tab)" secondary action that re-issues the authorize URL or the app's entry point; the `error`/`error_description`/`error_uri` triplet is shown in a `<details>` block for the developer.
2. **Unattributable error** (invalid/untrusted `redirect_uri`, unknown `client_id`): no outbound link at all — the page is terminal; copy is generic ("This sign-in request could not be completed."); an "About / help" link to Asmita's tenant-branded support URL is the only escape hatch.

### C4. Never reflect attacker-controlled strings (open-redirect adjacent)

The `client_id`, `client_uri`, `logo_uri`, and especially any free-text parameter must not be reflected into A15/A5 markup without strict allow-listing — otherwise the error page becomes a phishing vector inside Asmita's own origin. Auth0's `open_redirect_protection` feature is the product version of this rule: it "protects you from attackers injecting a malicious redirect URL" and, when it fires, "instead of redirecting, Auth0 will show the user an error page that tells them the login attempt was canceled and an `access_denied` error was returned"
[Auth0 — Open redirect protection](https://auth0.com/docs/get-started/applications/open-redirect-protection) (accessed 2026-10-17, confidence: High, tier: Primary).

**Analysis:** every reflected field on A5/A15 must be resolved from the **stored client registration** (a DB/registry lookup by `client_id`), never taken from the request. Unknown `client_id` ⇒ generic message, no client name rendered.

---

## (d) Open-redirect safety (A5/A15/A16 redirects) + A16 session-expired

### D1. Open-redirect prevention (OWASP + RFC 9700)

OWASP's Unvalidated Redirects Cheat Sheet prescribes the canonical controls: parse the URL and use
an allow-list for destinations; ensure the scheme/host are unambiguous; for open-redirector
scenarios use framework-local helpers ("Most frameworks offer functions that check whether a URL is
a local URL and whether it's well formed, for example ASP.NET's `IsLocalUrl()`"); reject any URL
carrying userinfo (`user:pass@host`) since many parsers treat it as part of the host; and, if a
redirect *must* be user-influenced, use an interstitial page showing the destination with a
"Continue" button
[OWASP — Unvalidated Redirects and Forwards Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Unvalidated_Redirects_and_Forwards_Cheat_Sheet.html)
(accessed 2026-10-17, confidence: High, tier: Primary). RFC 9700 (OAuth 2.0 Security BCP) §4.11
additionally requires the authorization server to validate `redirect_uri` against the
**exact** registered value (including path and query) and to refuse to redirect to any
un-registered URI — the reason A15's "unattributable" mode exists at all
[RFC 9700](https://www.rfc-editor.org/rfc/rfc9700.html) (accessed 2026-10-17, confidence: High,
tier: Primary). Microsoft's and Shopify's engineering blogs both publish the same helper contract
(`IsLocalUrl` / `isLocalUrl`: must start with `/` or `#`, must not start with `//` or `/\`, no
backslashes, no scheme) — "we do not simply look at whether the url starts with `/` because urls
like `/\\evil.com` … browsers treat as `//evil.com`"
[Microsoft — Prevent open redirects](https://learn.microsoft.com/en-us/aspnet/core/security/preventing-open-redirects)
(accessed 2026-10-17, confidence: High, tier: Primary),
[Shopify — Open redirect protection](https://shopify.dev/blog/open-redirect-protection) (accessed 2026-10-17, confidence: Medium, tier: Established).

**Analysis:** every "return to app" / "return to login" / "continue" link on A5, A15 and A16 must
resolve to a destination that is either (a) an exact-match `redirect_uri` already registered for
the pending `client_id`, or (b) an Asmita-internal route under the same origin, validated with an
`IsLocalUrl`-style check. No user- or request-supplied URL may ever be rendered as an `href` on
these pages.

### D2. A16 — session expired, continue (timing + focus + return-target)

WCAG 2.2 SC **2.2.1 Timing Adjustable (Level A)** is the normative floor: when a time limit is
set, the user must be able to turn it off, adjust it, or be warned at least **20 seconds** before
expiry and given at least **20 seconds** to extend with a simple action (extending must be possible
at least **10 times**); the exception applies only to limits that are essential, real-time events
[W3C — WCAG 2.2](https://www.w3.org/TR/WCAG22/) (accessed 2026-10-17, confidence: High, tier:
Primary). SC **3.2.6 Consistent Help (Level A)** and SC **4.1.3 Status Messages (Level AA)** are the
other two that bind A16 directly (see §E). The GOV.UK notification-banner pattern supplies the
focus mechanics: a `role="alert"` element "shifts focus to the notification when the page loads" —
which is what A16 needs when it is rendered *after* a timeout redirect
[GOV.UK Design System — Notification banner](https://design-system.service.gov.uk/components/notification-banner/)
(accessed 2026-10-17, confidence: High, tier: Primary — government design system). The Home Office
UCD manual's timer guidance adds: "Do not use an aria-live timer that is announced every second —
this can distract users from their tasks… Provide a single announcement that progress is coming to
an end, or use `role="timer"`"
[Home Office UCD manual](https://uc-manual.homeoffice.gov.uk/) (accessed 2026-10-17, confidence:
Medium, tier: Established).

**Analysis (recommended A16 behaviour):**
- The page's first heading is focused on load (`role="alert"` container, matching GOV.UK).
- Copy: "Your session has expired." + "Sign in again to continue." + the *pending action* if known
  ("You were about to grant *Acme Portal* access to your groups.") — resolved from the stored
  authorize-request state, not from a query string.
- Primary action = "Sign in and continue" which re-enters the authorize flow with the original
  `state`/`nonce`/`code_challenge` preserved, so the client's PKCE verification still passes.
  Secondary = "Cancel / return to *{client}*" (validates against the registered `redirect_uri`, or
  emits `access_denied` back to the client if no safe return exists).
- **Privacy consideration (conflict flagged):** three presentation modes are in use in the wild:
  dedicated page (Asmita's A16), modal-over-still-visible-content (bad on shared devices — leaks
  that a session existed), and silent redirect-to-login (no explicit "expired" explanation, poor
  for accessibility and user trust). Recommend the dedicated A16 page: it is the only mode that
  satisfies WCAG 4.1.3 (announces a status) and avoids leaking page content on a shared screen.
  This is a **design decision to be recorded in the wireframe**, not a settled industry standard —
  **no Primary source found** mandating one over the others; supporting evidence is Low-tier
  (see adjacent below).
- **Adjacent (flagged):** a UX pattern guide for session timeouts recommends hiding the
  pre-expiry content, focusing the heading of the timeout panel, and "validating the user's return
  target" so post-login navigation doesn't break
  [UX Pattern Guides — session timeout](https://uxpatternsguides.com/) (accessed 2026-10-17,
  confidence: Low, tier: **Low** — single-author pattern library, flagged). Microsoft's SPA
  guidance independently confirms the underlying mechanic: "when the access token expires, the
  Microsoft identity platform endpoint returns an `invalid_grant` error… the app should redirect
  the user to the login page"
  [Microsoft — Handle errors](https://learn.microsoft.com/en-us/entra/identity-platform/reference-error-codes)
  (accessed 2026-10-17, confidence: High, tier: Primary).

### D3. Lockout / rate-limit copy on A15 (conflict flagged)

OWASP's Bot Management Cheat Sheet advises returning a **generic** 429 and warns that a precise
`Retry-After` header "reveals information about the rate-limit bucket" and lets an attacker
distinguish IP- from account-based limits
[OWASP — Bot Management Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Bot_Management_Cheat_Sheet.html)
(accessed 2026-10-17, confidence: High, tier: Primary). The WSTG lock-out test, by contrast,
recommends the UI *reveal* lockout state and remaining time
[OWASP WSTG-ATHN-04](https://owasp.org/www-project-web-security-testing-guide/latest/4-Web_Application_Security_Testing/04-Authentication_Testing/04-Testing_for_Weak_Lock_Out_Mechanism)
(accessed 2026-10-17, confidence: High, tier: Primary).

**Analysis (conflict flagged):** reconcile by splitting the layers — the **HTTP response** is
generic (no `Retry-After` on 429 for credential-endpoint abuse, no bucket detail in the body,
per OWASP Bot Management), while the **A15 page copy** may show a coarse human message
("Too many attempts. Try again in a few minutes.") that does not disclose the exact threshold or
window (per WSTG's user-need, softened by OWASP's disclosure concern). The two prescriptions
conflict on the fine detail; neither mandates the other's layer.

---

## (e) WCAG 2.2 AA + OTP accessibility (A5/A15/A16, and the MFA screens they feed)

The full normative text is in WCAG 2.2 itself
[W3C — WCAG 2.2](https://www.w3.org/TR/WCAG22/) (accessed 2026-10-17, confidence: High, tier:
Primary). The Success Criteria that bind these three pages:

- **3.3.1 Error Identification (Level A)** — "If an input error is automatically detected, the item
  that is in error is identified and the error is described to the user in text." *Correction to a
  common misstatement:* this criterion is Level **A**, not AA.
- **3.3.3 Error Suggestion (Level AA)** — "If an input error is automatically detected and
  suggestions for correction are known… suggestions are provided, unless it would jeopardize the
  security or purpose of the content."
- **4.1.3 Status Messages (Level AA)** — a status message "is added to the accessibility tree with
  a role that programmatically determines whether assistive technologies present it to users"
  without receiving focus; A15/A16's "session expired" / "too many attempts" / "loading" messages
  are status messages.
- **3.2.6 Consistent Help (Level A)** — help mechanisms appear in the **same relative order** on
  every page; this constrains where A5/A15/A16 place their "Need help?" / support link relative to
  the login and registration screens.
- **2.4.3 Focus Order (Level A)** / **2.4.7 Focus Visible (Level AA)** — constrain A5's
  scope-group list and A16's heading-focus behaviour (see GOV.UK's `role="alert"` focus-shift
  pattern above).

### E1. OTP / passcode input (the MFA screen A5/A16 frequently continue into)

WCAG 2.2 adds **3.3.8 Accessible Authentication (Minimum) (Level AA)**, which requires an
authentication step that does not rely on a cognitive function test (memory, transcription,
puzzle-solving) unless an alternative exists. The WAI "Understanding" explainer shows a concrete
**failing** example: "an OTP code is broken up into 6 separate inputs and users cannot paste the
code into the first input field to fill all the others"
[W3C WAI — Understanding Accessible Authentication (Minimum)](https://www.w3.org/WAI/WCAG22/Understanding/accessible-authentication-minimum.html)
(accessed 2026-10-17, confidence: High, tier: Primary). The practical guidance:

- **Single input, `autocomplete="one-time-code"`, paste-friendly.** Web.dev: "Instead of using a
  series of inputs, use a single input element with the `autocomplete='one-time-code'` attribute…
  [it] enables the user to paste the code directly into the field", and warns against
  `type="number"` (breaks paste, changes semantics) and against auto-advancing focus on keypress
  (breaks paste and screen-reader users)
  [web.dev — Best practices for one-time code input](https://web.dev/articles/web-otp-best-practices)
  (accessed 2026-10-17, confidence: High, tier: Established — Google editorial).
  The `inputmode="numeric"` attribute is also recommended
  [MDN — inputmode](https://developer.mozilla.org/en-US/docs/Web/HTML/Global_attributes/inputmode)
  (accessed 2026-10-17, confidence: High, tier: Primary).
- **Segmented visual, single semantic input (optional pattern).** A two-layer approach — six visual
  cells over one real `<input>` — keeps the branded look without breaking paste; libraries exist
  for this (e.g. `input-otp`, whose README documents that "the browser's native OTP autofill
  mechanism breaks when an input is split into multiple elements"
  [Radix input-otp README](https://github.com/radix-ui/primitives/blob/main/packages/react/input-otp/README.md)
  (accessed 2026-10-17, confidence: Medium, tier: Low — library doc, flagged)). **Analysis:**
  if Asmita uses a segmented visual, it must be an enhancement over a single real input, not a
  replacement — this is the WCAG 3.3.8 pass/fail line.
- **Backup codes:** a list of one-time recovery codes, downloadable/copyable as plain text (they are
  not secrets in the OTP sense until used), presented without forced per-code transcription.

### E2. Form errors and instructions generally

WebAIM's form-validation guidance is the canonical practitioner reference: "Instructions should be
provided at the beginning of forms, in context", errors should be "associated with form fields"
(e.g. `aria-describedby`), and the "logical reading order" of the form must match the visual order
[WebAIM — Form validation](https://webaim.org/techniques/formvalidation/) (accessed 2026-10-17,
confidence: High, tier: Established). GOV.UK's notification banner explicitly says "Do not use a
notification banner to tell users about form validation errors — use the error message or error
summary components instead", and that banners are for *non-form* information
[GOV.UK Design System — Notification banner](https://design-system.service.gov.uk/components/notification-banner/)
(accessed 2026-10-17, confidence: High, tier: Primary).

**Analysis:** A15 is a *system* error page (banner pattern is appropriate, `role="region"` +
`aria-labelledby` for navigation-style, or `role="alert"` when focus must shift), whereas a
*validation* error on A5's form-like consent screen must use the error-summary + field-error
pattern, not a banner. Mixing the two is an explicit GOV.UK anti-pattern.

---

## (f) Loading / empty / skeleton accessibility

WCAG **4.1.3 Status Messages (Level AA)** is the binding criterion (see §E). The mechanics:

- **`aria-busy` delays, it does not announce.** MDN: `aria-busy` "indicates that an element is being
  modified and that assistive technologies may want to wait until the changes are complete before
  announcing them" — so a container marked `aria-busy="true"` while loading, and set to `false`
  when done, suppresses mid-load noise but will **not** itself announce the completed state
  [MDN — aria-busy](https://developer.mozilla.org/en-US/docs/Web/Accessibility/ARIA/Reference/Attributes/aria-busy)
  (accessed 2026-10-17, confidence: High, tier: Primary).
- **The live region must exist before it is updated.** A `role="status"` (polite) or `role="alert"`
  (assertive) element must be present in the DOM *before* its content changes, or assistive
  technologies may miss the update — this is a long-standing rule of the ARIA Authoring Practices
  [WAI-ARIA Authoring Practices — Live Regions](https://www.w3.org/WAI/ARIA/apg/patterns/alert/)
  (accessed 2026-10-17, confidence: High, tier: Primary). *Adjacent (flagged):* a 2026 practitioner
  write-up calls this an "aria-live watchdog" and adds that skeleton placeholders "should remain in
  the DOM for at least 1–2 seconds to prevent screen readers from announcing partial content"
  [mihcm.com design system](https://designsystem.mihcm.com/) (accessed 2026-10-17, confidence: Low,
  tier: **Low** — vendor design system, flagged).
- **Announce completion, not progress ticks.** A university accessibility standard instructs:
  "Announce the completion of a progress bar through `aria-live='polite'`"
  [NYU — Web accessibility testing standards](https://www.nyu.edu/about/policies-compliance/accessibility-standards-and-practices/testing-standards.html)
  (accessed 2026-10-17, confidence: Medium, tier: Established).
- **`aria-busy` on a skeleton conflicts with the announcement (conflict flagged).** A GitHub
  accessibility issue on Microsoft's Fluent UI documents the tension directly: marking a loading
  skeleton with `aria-busy="true"` "suppresses the very live announcement that WCAG 4.1.3 requires"
  when the skeleton is replaced by content
  [Fluent UI issue #32974](https://github.com/microsoft/fluentui/issues/32974) (accessed 2026-10-17,
  confidence: Medium, tier: Low — single issue thread, flagged). **Analysis:** for A5/A15/A16,
  keep the skeleton `aria-hidden="true"` (it is visual only) and drive a separate always-present
  `role="status"` region that is updated to "Loading…" then to the final state — this satisfies
  both the watchdog rule and Fluent UI's observed failure mode.

**Analysis (three states, one pattern):** every async surface on these pages — the consent grant
load, the authorize-request resolution behind A15, the session-state check behind A16 — should use
the same three-part pattern: (1) `aria-hidden` skeleton (no `aria-busy` on the live region), (2)
always-in-DOM `role="status"` region announcing "Loading…", (3) the region is updated to the final
message ("Access granted", "Session expired", an error description) and focus is moved only if the
page is a terminal error state (A15 unattributable mode, A16).

---

## Conflicts, gaps and adjacent findings (summary)

**Conflicts flagged in this axis:**

1. `access_denied` presentation: neutral/amber (Basecamp, "looks scary, but it's not really an
   error") vs red error (zudoku). Recommend neutral.
2. Lockout disclosure: generic HTTP 429, no `Retry-After` bucket detail (OWASP Bot Management) vs
   reveal lockout state/remaining wait in the UI (OWASP WSTG-ATHN-04). Recommend split layers:
   generic response, coarse human message.
3. Session-expiry presentation: dedicated page (A16) vs modal vs silent redirect-to-login. Recommend
   dedicated page (WCAG 4.1.3 + shared-device privacy).
4. `aria-busy` on skeletons suppresses the WCAG 4.1.3 live announcement (Fluent UI issue). Recommend
   `aria-hidden` skeleton + separate always-present `role="status"` region.

**Evidence gaps (no Primary source found):**

- GitHub's consent-screen UI copy — only GitHub's OAuth *API* docs are citable; no official
  documentation of the rendered consent page's strings or layout was found.
- No source mandates per-scope checkboxes on the consent screen (only the Low-tier PropelAuth blog
  argues for it).
- Okta's consent-screen UI: the "Allow" verb and layout rest on a Low-tier third-party
  walkthrough; Okta's own docs cover the *grants* model (`/api/v1/grants`) but not the rendered
  consent page's copy.
- No normative source mandates one session-expiry presentation mode over another.

**Adjacent findings worth carrying into UX.2:**

- Auth0's `action:resource_name` scope convention (`read:posts` → "Posts: read and write your
  posts") is a directly portable naming rule for Asmita's scope taxonomy, not just a rendering
  trick — it decides whether A5 can group scopes mechanically.
- Microsoft's dual display-name/description strings per scope (user-consent vs admin-consent) map
  cleanly onto Asmita's multi-tenant model, where a tenant admin may see a different prompt than a
  citizen user.
- GOV.UK's rule "use error message/summary components for validation errors, banner for system
  messages" gives A5 (form-like) and A15 (system) two distinct component families — useful for
  UX.1's base-component inventory.
- `input-otp`/`autocomplete="one-time-code"` single-input pattern is the WCAG 3.3.8 pass line for
  the TOTP screens (M2.4) that A5/A16 continue into; segmented visuals must be an enhancement
  layer only.



