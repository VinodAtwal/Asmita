# Technical research — session cookie, account-surface gating, step-up, remember-device

- **Date**: 2026-11-04
- **Scope**: design inputs for **`033-session-bootstrap`** (browser session cookie, real
  `SessionResolver`, authenticated account surface + B6/B7, step-up, remember-device,
  cookie hardening) — the sibling slice promised by `032d` §8 Q2a/Q3 (D11) and `032c` §8 Q5.
- **Style**: follows `2026-10-22-technical-authn-credential-mfa-seams.md` — every non-obvious claim
  cites a local `file:line` (repo or the pinned upstream clones in `.refs/`) or a URL.
- **Standing decisions this report does NOT re-open**: server-side `authn.sessions` with
  revocation + reuse-eraser already built (M2.2); the no-mutating-GET doctrine; the strict
  Origin/Referer 403 defence introduced in `032c` D6; step state lives on `authn.auth_requests`
  (umbrella D-S3), never a cookie.
- **Local upstream references**: `.refs/kratos@b86338da` (2026-07-29), `.refs/zitadel@8a54a2a`
  (2026-10-06), `.refs/keycloak@3c612ce` (2026-10-08; shallow pin without tags — **exact version
  unverified**), plus `.refs/fosite`, `.refs/keto` (not central here).

---

## 1. Executive summary

Every mature OP we inspected issues a **small, HttpOnly, Secure cookie that is resolved
server-side on every request** — Kratos puts a session token in an encrypted gorilla-cookie and
re-reads the DB row per request (`.refs/kratos/session/manager_http.go:198,274,284`), Zitadel's
login V2 puts an **HMAC-signed envelope of `{id, token}` pairs** that is still validated against
its session API (`apps/login/src/lib/cookies.ts:44-50`, `apps/login/src/lib/oidc.ts:48-53`), and
even Keycloak's "signed" `KEYCLOAK_IDENTITY` token is worthless without a server-side session
lookup (`AuthenticationManager.java:938-943`). So for Asmita — which already has
`authn.sessions`, revocation, and a reuse eraser — the correct shape is an **opaque token in a
`SameSite=Lax` cookie, tenant-path-scoped in path mode / `__Host-` in host mode, with cookie
Max-Age derived from (never authoritative over) the server row**; a self-contained cookie buys
nothing on revocation and buys a PII/entropy liability (OWASP: session id "must be meaningless";
Zitadel's cookie carrying `loginName` is a counter-example). On CSRF, OWASP documents strict
**Origin/Referer verification as a legitimate standalone mitigation** *only if* requests lacking
usable origin headers are rejected (not skipped), no GET mutates state, and `Origin: null`/
missing ≠ same-origin — which our existing 403 defence mostly does; SameSite=Lax is explicitly
"defense in depth … not a replacement for a CSRF token". The account surface should follow
Kratos' one-wrapper pattern (browser → 303 to login with `return_to`, JSON → 401) plus
Keycloak/Okta-style `auth_time`/`max_age` recency gating for sensitive actions, and nav entries
hidden by feature flags rather than dead links (Keycloak account-ui). "Remember device" must be a
**separate, MFA-only, opt-in, server-revocable cookie** (Auth0's `auth0-mf`: 7-day idle / 30-day
absolute defaults, per-user invalidate endpoint) — never a shortcut around password auth, and
never carried by the session cookie itself. Hardening: `__Host-` where path allows, never
`Domain=`, salted-hash session ids in logs (OWASP; Keycloak masks cookie values in access logs by
default), and lessons from CVE-2025-12390 (session-id reuse + logout that assumes cookies exist)
and CVE-2026-97176 (step-up bypass when a cookie authenticator trusts a session's carried-over
LoA).

---

## 2. R1 — Session cookie mechanics for a web OP

### (a) Opaque server-side id vs signed/self-contained payload

**Kratos — opaque token, encrypted cookie, DB-verified every request.**
- Cookie name `ory_kratos_session` (`.refs/kratos/driver/config/config.go:231-232`, configurable
  `:567`).
- Value: gorilla `sessions.CookieStore` cookie containing `session_token`, `expires_at`, and a
  fresh `nonce` ("Guarantee new kratos session identifier") — `session/manager_http.go:198-200`;
  store built with `sessions.NewCookieStore(...)` + `HttpOnly=true`, `Secure` from config,
  `MaxAge 0` unless persistent — `driver/registry_default.go:600-623`. (gorilla CookieStore
  **encrypts** values with the configured block key.)
- Resolution: `extractToken` → `GetSessionByToken(ctx, token)` → `IsActive()` or reject —
  `session/manager_http.go:225-246,261-289`. **Revocation immediacy = row check per request**;
  cost = one indexed lookup.
- Logout: revoke row by token **and** `cookie.Options.MaxAge = -1; cookie.Save` —
  `session/manager_http.go:311-335`.
- Refresh: re-issue cookie only when cookie expiry < session expiry —
  `session/manager_http.go:117-140`.

**Zitadel v2 login cookie — signed envelope around a server-side token (multi-session).**
- Cookie name `sessions`; JSON array of entries
  `{id, token, loginName, organization, creationTs, expirationTs, changeTs, requestId}`; each
  entry HMAC-signed — `.refs/zitadel/apps/login/src/lib/cookies.ts:14-23,29-50`; signature =
  HMAC-SHA256 with an HKDF-derived key from `ZITADEL_SESSION_COOKIE_SECRET` (≥32 chars, rotation
  via comma-separated list; first signs, all verify) —
  `apps/login/src/lib/session-cookie-signature.ts:1-40,90-110`; unsigned/tampered entries are
  ignored (`cookies.ts:52-59`).
- The token is **not** self-contained: the app sends `sessionId`+`sessionToken` to the Zitadel API
  (`apps/login/src/lib/oidc.ts:48-53`); no valid cookie ⇒ no session
  (`src/app/login/route.ts:48`).
- Size budget: `MAX_COOKIE_SIZE = 3500` (browser ~4096 cap), overflow evicts oldest entry —
  `cookies.ts:14,114-119`.
- Note: the signed (not encrypted) envelope exposes `loginName` (PII) to any cookie reader — see
  R5/OWASP "session id must be meaningless".

**Keycloak — signed self-contained `KEYCLOAK_IDENTITY`, but re-validated against the server
session.**
- Cookie names/types registry: `KEYCLOAK_IDENTITY`, `KEYCLOAK_SESSION`, `KEYCLOAK_REMEMBER_ME`,
  `AUTH_SESSION_ID`, `KC_STATE_CHECKER`, `KC_RESTART` —
  `.refs/keycloak/server-spi-private/.../cookie/CookieType.java:13-53`.
- `createLoginCookie`: `IdentityCookieToken` encoded via `session.tokens().encode(...)` (JWS;
  validated with `TokenTypeCheck TOKEN_TYPE_KEYCLOAK_ID`,
  `AuthenticationManager.java:195`) —
  `services/.../managers/AuthenticationManager.java:872-881`. `KEYCLOAK_SESSION` = **SHA-384 of
  the session id**, deliberately **not** HttpOnly ("used for OpenID Connect Iframe Session
  support") — `:883-888`.
- **Revocation still depends on the server session**: `authenticateIdentityCookie` verifies the
  signature *and* resolves `authResult.session()`; if the persisted session is gone ⇒ expire the
  cookie and return null — `:931-946`. Idle/absolute checks before that
  (`sessionIdleOk`/`sessionMaxOk`, `:240-241`); `setLastSessionRefresh` on each use (`:944`).

**Trade-off summary (evidence-based):** a signed/self-contained payload without a per-request
server lookup cannot be revoked — and every upstream we checked *does* look up server state per
request anyway. Kratos = simplest (opaque + encrypted transport); Zitadel = signed envelope
purely for tamper-evidence of a multi-account picker, still server-resolved; Keycloak = signed
for integrity of the embedded `session_state`, not for trust.

**→ Recommendation (R1a):** put an **opaque, CSPRNG session id (≥128 bits; consider the OWASP id
+ secret-verifier split with the verifier stored as SHA-256)** in the cookie and resolve
`authn.sessions` server-side on every request — one indexed row read, immediate revocation (you
already built revoke + reuse-eraser). Do **not** move claims/subject/tenant into the cookie (no
revocation, PII/entropy exposure). Optional: HMAC-sign the cookie envelope (Zitadel-style) only
as tamper-evidence on top of the opaque token; it adds integrity, not trust. Cookie stays small
(<200 B) vs Keycloak's full token.

### (b) Flags: HttpOnly, Secure, SameSite — which value for an OP?

- **Lax is the OP default everywhere we looked**: Kratos default `"Lax"` for both
  `cookies.same_site` and `session.cookie.same_site`
  (`.refs/kratos/driver/config/config.go:1418-1431,1495-1500`; tests assert Lax,
  `config_test.go:661-663`); Zitadel login cookie `sameSite: "lax"` with the in-code rationale
  **"This allows cookies during top-level navigation while blocking cross-origin requests"**,
  `none` only when iframe-embedded (`.refs/zitadel/apps/login/src/lib/cookies.ts:36-50`); base
  cookie handler defaults `secureOnly=true, httpOnly=true, SameSite=Lax, Path=/`
  (`.refs/zitadel/internal/api/http/cookie.go:29-35`).
- **Keycloak uses SameSite=None for its federation/SSO cookies**:
  `CookieScope.FEDERATION(None, httpOnly=true)`, `FEDERATION_JS(None, false)`,
  `INTERNAL(Strict, true)`, with the comment "Federation cookies are available **after redirect
  from applications**, and are also available in an iframe context unless the browser blocks
  third-party cookies" — `.refs/keycloak/server-spi-private/.../cookie/CookieScope.java:5-25`;
  `DefaultCookieProvider` downgrades `None→Lax` on non-secure contexts
  (`services/.../cookie/DefaultCookieProvider.java:54-56`) and sets `Secure` from
  `isSecureContext` (`:67`).
- **Why Lax, not Strict, for an OP:** RP→OP is a *cross-site top-level navigation* (the
  `/authorize` redirect). `SameSite=Strict` withholds the cookie from it ⇒ SSO silently broken
  (every authorize = login prompt). OWASP: "Lax sends cookies on cross-site top-level navigations
  that use safe HTTP methods … Withholds them from other cross-site requests"; Strict "prevents
  cookies … including top-level navigations from external links. This can disrupt legitimate
  navigation into an application" (OWASP CSRF Cheat Sheet, *SameSite (Cookie Attribute)*,
  https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html).
  Our own OP's POSTs (login/consent form posts to `/t/{slug}/...`) are **same-site** requests ⇒
  cookie sent under Lax regardless. `None` is only needed if an RP embeds the OP in a cross-site
  **iframe** (Keycloak's rationale) or for cross-site XHR — Asmita needs neither today. Caveats to
  record: browsers without the attribute differ (only Chromium defaults Lax), and Chromium allows
  cookies on cross-site top-level **POST** ~2 minutes after set (OWASP, *Limitations of
  SameSite*) — so set the attribute explicitly, always.
- HttpOnly + Secure: mandatory per OWASP Session Management Cheat Sheet (*Secure Attribute*,
  *HttpOnly Attribute*,
  https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.md); Kratos
  forces `HttpOnly=true` (`registry_default.go:603`), Zitadel defaults
  `httpOnly:true, secureOnly:true` (`cookie.go:30-33`).

**→ Recommendation (R1b):** `HttpOnly; Secure; SameSite=Lax` explicitly set (never rely on
defaults). Not `Strict` (breaks inbound RP→OP top-level redirects), not `None` (no
iframe/cross-site-XHR requirement). Document the Chromium 2-minute Lax-POST quirk as a reason the
Origin check (R2), not SameSite, carries CSRF.

### (c) Path/Domain scoping: tenant path prefix vs host-only vs Domain

- **Keycloak scopes to the realm path**: `getRealmCookiePath` = `.../realms/{realm}/`
  (KEYCLOAK-5270) — `AuthenticationManager.java:921-925`; default `CookiePath.REALM` in
  `CookieType.java:91`; resolved per request by `services/.../cookie/CookiePathResolver.java`. No
  `Domain` is ever set by `DefaultCookieProvider` (`:62-70`) ⇒ **host-only**.
- **Kratos**: optional `session.cookie.path` / `session.cookie.domain` config applied at issue
  (`session/manager_http.go:152-158`, `registry_default.go:605-611`), default none ⇒ host-only,
  Path `/`.
- **Zitadel**: `Path: "/"` default; supports `__Host-`/`__Secure-` prefixes and strips `Domain`
  when `__Host-` is used (`cookie.go:12-15,144-163`). The V1 login CSRF cookie **is**
  `__Host-`-prefixed (`internal/api/ui/login/login.go:285-290`).
- **OWASP stance**: "The `Domain` attribute should not be set (restricting the cookie just to the
  origin server) and the `Path` attribute should be set as restrictive as possible" — but also
  warns path isolation is weak ("any web application can set cookies for any path on that host",
  *Domain and Path Attributes*) and `__Host-` **requires** `Path=/` ("Cannot be (over)written
  from another subdomain … cannot have a Domain attribute. Must have the path of `/`. Must be
  marked as Secure", OWASP CSRF Cheat Sheet, *Using Cookies with Host Prefixes*).

**Key tension for Asmita**: `__Host-` and `/t/{slug}` path scoping are mutually exclusive
(prefix mandates `Path=/`). Keycloak's precedent shows the realm-path equivalent works fine when
you don't use prefixes.

**→ Recommendation (R1c):** **path mode** → cookie `Path=/t/{slug}` (mirrors Keycloak's per-realm
path; prevents cross-tenant cookie collisions on a shared host, incl. two tenants open in one
browser); **host mode** (`{slug}.host`) → host-only cookie with `Path=/` **and `__Host-`
prefix**. Never set `Domain` (subdomain sharing ⇒ cookie tossing + OWASP CSRF sheet's
CNAME/subdomain warning). State explicitly in the design: `__Host-` cannot be used in path mode.

### (d) Fixation, expiry alignment, logout clearing

- **Cookie Max-Age derived from server row, never authoritative**: Kratos sets
  `MaxAge = time.Until(session.ExpiresAt)` when persistent and refreshes only upward
  (`session/manager_http.go:189-196,117-140`); `ActivateSession` computes
  `ExpiresAt = authenticatedAt + lifespan` server-side (`:516`). Keycloak: `maxAge =
  DEFAULT_MAX_AGE` (session cookie) or the realm SSO max lifespan when remember-me
  (`AuthenticationManager.java:877-881`), idle/absolute enforced server-side (`:240-241`).
- OWASP: "Session timeout management and expiration must be enforced server-side. If the client
  is used to enforce the session timeout … an attacker could manipulate these" and idle **and**
  absolute timeouts are both required (*Automatic Session Expiration*).
- **Fixation / rotation on privilege change**: OWASP — "The session id must be renewed or
  regenerated … after any privilege level change … mandatory to prevent session fixation"
  (*Renew the Session ID After Any Privilege Level Change*); login CSRF pre-sessions must be
  destroyed, not transitioned (CSRF sheet). Upstream behaviours: Kratos regenerates the cookie
  nonce on issue and rotates the anti-CSRF token when the identity changes
  (`manager_http.go:166-183,200`); Keycloak, on successful flow, **removes the previous user
  session** if the cookie pointed at a different one and re-issues cookies
  (`AuthenticationManager.java:966-981`).
- **Logout**: cookie clear must be paired with server-side invalidation — OWASP: "deleting a
  cookie alone does not invalidate a stolen copy of the session ID" and recommends `Max-Age` in
  the past plus server invalidate, optionally `Clear-Site-Data: "cookies", "storage"` on logout
  (*Session Expiration*, *Web Caching and Clear-Site-Data*). Kratos `MaxAge=-1` +
  `RevokeSessionByToken` (`manager_http.go:326-333`); Keycloak `expire()` sets `maxAge =
  EXPIRED` and separately kills the server session (`DefaultCookieProvider.java:110-125`,
  `AuthenticationManager.java:908-911`).

**→ Recommendation (R1d):** align `idle_expires_at` (sliding, server-side) and `expires_at`
(absolute) as **server authority**; set cookie `Max-Age` ≤ `min(time-to-expires_at,
time-to-idle)` at issue and re-issue on activity (Kratos `RefreshCookie` pattern); never extend
server expiry from cookie contents. On login/step-up: new session row + fresh cookie value (you
already create the row at consent-finalize — reuse that moment as the fixation boundary). On
logout: revoke row **and** send `Max-Age=-1` with identical name/Path/Host (a mismatched Path
leaves a live cookie — Keycloak's `expire` deliberately re-resolves the same path,
`DefaultCookieProvider.java:114`); consider `Clear-Site-Data` only on the "sign out everywhere"
path (it wipes all storage for the origin).

---

## 3. R2 — CSRF defence when cookies exist

**OWASP's exact stance** (Cross-Site Request Forgery Prevention Cheat Sheet,
https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.md):

- The principles list includes both "**Consider verifying the origin with standard headers**" and
  "**Do not use GET requests for state changing operations**", alongside "add CSRF tokens to all
  state-changing requests" as the default when the framework has none.
- The dedicated section **"Using Standard Headers to Verify Origin"** defines it as a mitigation
  method: compare `Origin` (or `Referer` if Origin absent) to the target origin; headers are
  forbidden headers (browser-set only). Its hard conditions: make the match strong (whole origin,
  not suffix), and — verbatim — **"If neither header establishes a trusted source origin, reject
  the protected state-changing request unless another configured CSRF defense, such as a valid
  CSRF token, succeeds. Missing headers and `Origin: null` are not evidence of a same-origin
  request."** So Origin verification *is* a recognised primary-class defence, but only if
  **absent ⇒ reject** (or fall back to a token). It also warns intermediaries strip
  `Origin`/`Sec-*`, and that you must "review legitimate requests that lack usable origin
  information and provide an explicit fallback … Do not bypass CSRF validation merely to preserve
  compatibility."
- **SameSite is explicitly defence-in-depth**: "`SameSite` is useful as a defense-in-depth
  control but it does not replace a proper CSRF defense in most deployments." *When SameSite May
  Be Sufficient On Its Own* requires **all** of: no shared registrable domain with untrusted
  hosts; **no GET/state-changing safe methods**; `Strict`, or `Lax` + `__Host-` + a strict audit
  of every GET handler; **plus** Origin/Referer verification for defence in depth; and acceptance
  of browsers that don't enforce it. Notable gaps listed: Lax allows safe-method top-level POSTs
  within ~2 min of set; SameSite is registrable-domain scoped (sibling subdomains are
  "same-site"); client-side CSRF is unaffected.
- **Fetch Metadata**: modern alternative — reject `Sec-Fetch-Site: cross-site` on non-safe
  methods; "a fallback to standard origin verification headers **is a mandatory requirement** for
  any Fetch Metadata implementation". Directly relevant to Asmita: **Go ≥1.25 ships
  `net/http.CrossOriginProtection`** implementing `Sec-Fetch-Site` validation in the stdlib (cited
  in the cheat sheet, *Built-In Or Existing CSRF Implementations*;
  https://pkg.go.dev/net/http@go1.25#CrossOriginProtection).
- **When a synchronizer token is still required**: when you cannot guarantee absent-origin ⇒
  reject (header-stripping proxies/privacy), for legacy clients, or per the sheet's default
  recommendation; token patterns must be session-bound HMAC (naive double-submit is
  "DISCOURAGED" — bypassable by cookie injection from a sibling subdomain).
- **GET-mutation avoidance**: "Do not use GET requests for state changing operations. If for any
  reason you do it, protect those resources against CSRF" — plus `Lax`'s safe-method hole is
  called "the single most common way SameSite-based defenses fail".

Upstream practice: **Kratos uses a synchronizer/double-submit token (`nosurf`)** on top of
SameSite=Lax, with HttpOnly token cookie keyed by a hash of the public URL —
`.refs/kratos/x/nosurfx/nosurf.go:181-224,285-298` (no Origin check found in Kratos). **Zitadel
V1 login uses `gorilla/csrf` with a `__Host-`-prefixed cookie**
(`.refs/zitadel/internal/api/ui/login/login.go:259-290`); its `checkOrigin` is for API-token
client origins, not cookie CSRF (`internal/api/authz/context.go:185`); login V2 (Next.js server
actions) shows no explicit Origin code — *inference*: framework-level server-action origin
enforcement — **unverified**.

**→ Recommendation (R2):** keep the existing strict Origin/Referer same-origin 403 as the
**primary** CSRF defence on all state-changing methods (POST/PUT/PATCH/DELETE), hardened to
OWASP's exact conditions: (1) reject when `Origin` absent **and** `Referer` absent/unparsable —
never skip; (2) reject `Origin: null` explicitly; (3) full-origin comparison (scheme+host+port),
behind one configured target-origin when proxied; (4) no mutating GET anywhere (already doctrine
— keep it a lint/test, since it is the precondition that makes Lax non-bypassable); (5)
same-origin `POST` from our own pages is unaffected by Lax. **Add Fetch Metadata as
belt-and-braces** via Go's stdlib `CrossOriginProtection` (or hand-rolled `Sec-Fetch-Site` reject
on unsafe methods) — it costs nothing and covers any Origin-stripping path. **A synchronizer
token is not required** for the cookie-authenticated browser flows while (1)–(4) hold; introduce
one only if we must tolerate proxies that strip `Origin`/`Referer` on cookie-authenticated
routes (Kratos/Zitadel both chose tokens — reasonable but more plumbing: hidden form field per
page + regeneration on identity change, `manager_http.go:166-183`). SameSite=Lax stays as
defence-in-depth, never as the argument.

---

## 4. R3 — Upstream account/self-service surfaces

**Kratos — session check → redirect pattern (the cleanest reference).**
- Wrapper: `SessionHandler().IsAuthenticated(handler, onUnauthenticated)` — fetch full session
  into context, else run the fallback — `.refs/kratos/session/handler.go:917-935`.
- Settings routes: **browser GET** without session ⇒ `http.Redirect(...)` 303 to the login flow
  with the original URL carried as `return_to` (`redir.TakeOverReturnToParameter`); **JSON
  request** ⇒ `NewErrNoActiveSessionFound` (401-ish) —
  `.refs/kratos/selfservice/flow/settings/handler.go:106-118`; API flow variant passes `nil`
  fallback (`:120`).
- **Recent-authentication (step-up) before sensitive settings**: `IsPrivileged` =
  `authenticated_at + privileged_session_max_age > now`
  (`session/manager_http.go:529-548`); on failure the browser is redirected to
  `/self-service/login/browser?aal=aal2&return_to=<original>` (`:353-363`), and the settings docs
  describe `?refresh=true&return_to=<current-url>` re-login (`settings/handler.go:597`).
- **Session listing/revocation self-service**: `GET .../sessions` (`listMySessions`),
  `DELETE .../sessions` (bulk), `DELETE .../sessions/{id}` — current session *cannot* be revoked
  this way ("use the logout flow instead") — `session/handler.go:726,789,811,877`; admin listing
  `:421`.

**Keycloak — account console v2.**
- Page shell is cookie-authenticated (`init()` → `authenticateIdentityCookie`) —
  `services/.../resources/account/AccountConsole.java:91`; the **REST API is
  bearer-authenticated**: `BearerTokenAuthenticator` … `throw new NotAuthorizedException("Bearer
  token required")`, plus audience/role/service-account checks —
  `services/.../resources/account/AccountLoader.java:120-138`. The SPA obtains tokens through the
  OIDC flow on the same SSO cookie; on session loss `KeycloakContext` does
  `keycloak.onAuthLogout = () => keycloak.login()` —
  `js/libs/ui-shared/src/context/KeycloakContext.tsx:65`.
- **Not-yet-available features**: the shell template publishes feature flags
  (`isAuthorizationEnabled`, `deleteAccountAllowed` = role ∧ required-action enabled,
  `isLinkedAccountsEnabled`, …) — `AccountConsole.java:183-200`; the SPA **drops routes and nav
  items whose flag is false** — `js/apps/account-ui/src/root/Root.tsx:35` ("Do not add route
  disabled via feature flags"), `root/PageNav.tsx:63,110`, and conditional rendering e.g.
  `personal-info/PersonalInfo.tsx:163`.
- **Sessions/grants listing**: `SessionResource` — `GET` current user's sessions,
  `GET .../devices` (online + offline merged), `DELETE` all (optional keep-current),
  `DELETE .../{id}` — `services/.../resources/account/SessionResource.java:79-104,140-178`;
  consent/application grants exposed via `AccountRestService` methods surfaced to the UI as
  `getApplications`/`deleteConsent` (`js/apps/account-ui/src/index.ts` exports).
- **Step-up / recent authentication**: `OIDCLoginProtocol.requireReauthentication` =
  `prompt=login` OR `auth_time + max_age < now` OR `kc_action` required-action with its own
  `maxAuthAge` — `services/.../protocol/oidc/OIDCLoginProtocol.java:546-592`; enforced in the
  browser flow by `CookieAuthenticator`: cookie SSO is *skipped* when re-auth is required
  (`FORCED_REAUTHENTICATION`), and when the requested ACR/LoA exceeds the session's previously
  achieved level, "The cookie alone is not enough and other authentications must follow" —
  `services/.../authentication/authenticators/browser/CookieAuthenticator.java:44-100`
  (`:64-65`).

**Okta** (step-up docs): `acr_values` + `max_age` on `/authorize`; evaluation order = factor
policy → app policy → `acr_values`; **"if the user has a session, the previously satisfied
authenticators are considered before prompting for factors"**; unmet requirement ⇒
`error=unmet_authentication_requirements`; `max_age=0` forces re-auth —
https://developer.okta.com/docs/guides/step-up-authentication/main/. Auth0 equivalent:
`acr_values=http://schemas.openid.net/pape/policies/2007/06/multi-factor` to demand MFA —
https://auth0.com/docs/secure/multi-factor-authentication/customize-mfa.

**→ Recommendation (R3):**
1. **Gating**: copy Kratos' single wrapper for every authenticated account route: session resolve
   ⇒ handler; browser ⇒ 303 to `/t/{slug}/login?return_to=<original>`; JSON ⇒ 401. This is
   exactly what the production `SessionResolver` seam needs to feed (deny-closed default stays
   for prod-unwired posture).
2. **Nav availability**: render nav/route entries from flags derived from
   `tenantconfig.Effective` capabilities (Keycloak's `isVisible`-flag pattern), so a not-yet-built
   feature is hidden, not a dead link/404.
3. **Sensitive actions** (password change, revoke-all sessions, credential add/remove): require
   recency — `now - authenticated_at < stepup_max_age` **or** achieved AAL ≥ required (Kratos
   `IsPrivileged` / Keycloak `requireReauthentication`), else 303 into a re-auth flow with
   `return_to`; expose it later as OIDC `max_age`/`acr_values` on `/authorize` (Keycloak/Okta do
   it that way), consistent with your existing `urn:asmita:acr:pwd|:mfa`.
4. **Session/grant listing**: precedent is universal (Kratos `listMySessions`, Keycloak
   `SessionResource` devices + consent `getApplications`); your `authn.sessions` + grants tables
   already support it — list (id, device/UA, ip, issued_at, last_active_at, current-flag) +
   revoke-others + revoke-all, matching OWASP's user-facing session-monitoring recommendation.

---

## 5. R4 — "Remember this device / don't ask MFA again"

**Auth0 — separate MFA cookie, idle+absolute TTLs, per-user revocation.**
- "When you allow the user to skip MFA, a **cookie is stored in the user's browser**";
  controlled by `api.multifactor.enable(provider, { allowRememberBrowser: true/false })` in
  Post-Login Actions; **default off** for the Action property —
  https://auth0.com/docs/secure/multi-factor-authentication/customize-mfa (*Change frequency of
  MFA prompts*).
- TTLs (Guardian settings `PUT /api/v2/guardian/settings`):
  `mfa_session_inactivity_timeout` default **604800 s (7 days)**,
  `mfa_session_overall_timeout` default **2592000 s (30 days)**; dashboard "Idle Trusted Browser
  Lifetime 7 days (1 h–30 d) / Maximum Trusted Browser Lifetime 30 days (1 h–90 d)" (same docs
  page).
- Cookie names `auth0-mf` / `auth0-mf-compat`, renewed on each `/authorize` up to the max
  lifetime — Auth0 support article *Auth0 Multifactor Authentication Session Cookie Lifecycle*
  https://support.auth0.com/center/s/article/auth0-multifactor-authentication-session-cookie-lifecycle-and-customization
  (**page itself did not render; title+snippet only**), corroborated by community threads naming
  the same cookies
  (https://community.auth0.com/t/ability-to-set-mfa-cookies-settings-independent-of-the-main-authentication-sessions-cookies-settings/157482).
- **Persistence is coupled to tenant session settings** (a real limitation): "The tenant session
  settings … apply to both the standard session cookies and the multi-factor authentication
  cookies" —
  https://support.auth0.com/center/s/article/inconsistencies-with-remember-this-device-for-30-days-option-and-ephemeral-sessions.
- **Revocation**: "prompt the specific user for MFA during their next login by calling the Auth0
  Management API **Invalidate Remember Browser** endpoint" (customize-mfa docs).
- Scope: it skips **only the MFA prompt** — primary auth still runs; can be forced off per rule
  and MFA re-demanded via `acr_values` (docs). Known operational hazard: loops when Actions
  re-enable MFA on silent/refresh flows unless `completedMfa` is checked (Auth0 community,
  multiple threads — secondary).

**Okta — device token (`DT`) cookie.**
- "If the sign-on (or app sign-on) policy allows remembering the device, then the end user can
  choose if Okta should remember the current device" —
  https://developer.okta.com/docs/reference/api/authn/ (Authn API `rememberDevice` on factor
  verify; **exact text spot-checked via search snippet only**).
- "Every request to Okta (or at least to login pages) automatically generates a DT cookie" —
  Okta Support KB *How Device Token Works*
  https://support.okta.com/help/s/article/How-does-the-Device-Token-work (**JS-rendered; snippet
  only**). Okta describes `DT` as "a secure, first-party cookie … stored on [the device] after
  successful authentication to enable 'Remember Device' functionality for MFA" (quoted on
  IT-policy pages, secondary). "'Remember this device' just adds a browser cookie. If the user
  clears their browser cache, they'll get prompted again" (Okta community answer, secondary).
  TTL: policy-driven — **not verified**.
- Redirect auth docs confirm device-remember storage is cookie-based: "cookies that are used to
  remember the device" — https://developer.okta.com/docs/guides/redirect-authentication/.

**Keycloak — no remember-device cookie.**
- Remember-me = a **username prefill** cookie (`KEYCLOAK_REMEMBER_ME`, value
  `username:<urlencoded>`, `defaultMaxAge(YEAR)`) read only to prefill the login form —
  `CookieType.java:41-44`, `AuthenticationManager.java:891-906`; plus a *longer session lifespan*
  for remember-me sessions (`ssoSessionMaxLifespanRememberMe`, `:877-887`) with a `REMEMBER_ME`
  column on the persisted session
  (`model/jpa/.../PersistentUserSessionEntity.java:174`).
- OTP skipping is **policy, not device trust**: `ConditionalOtpFormAuthenticator` skips/forces OTP
  by user attribute (`otpControlAttribute` = `skip|force`), role, or request-header regex
  (header-skip only from a trusted proxy) —
  `.refs/keycloak/services/.../browser/ConditionalOtpFormAuthenticator.java:55-100,176-215`;
  otherwise default = require OTP (`:104-114`).

**What the cookie buys an attacker (analysis, marked inference):** possession of a
remember-device cookie + the user's primary credentials ⇒ MFA skipped for that user+browser
until TTL (Auth0/Okta skip *only* second factor; password/passkey still required — so it is
weaker than a session cookie but directly undermines the "something you have"). If bound to
nothing (no user binding, no method binding, no revocation), it becomes a durable MFA bypass on a
shared/compromised browser.

**→ Recommendation (R4):** implement remember-device as a **separate cookie**, not a field of the
session cookie: opaque random device id (or HMAC-signed `{subject, methods, exp}` envelope),
`HttpOnly; Secure; SameSite=Lax`, host-only (or tenant-path like the session cookie), TTL = config
keys with Auth0's defaults (**idle 7 d / absolute 30 d**) from `tenantconfig.Effective`
(per-tenant on/off, **off by default**). Server-side record bound to
`(tenant_id, subject, device/browser fingerprint-lite, amr covered)`; **issued only after a
successful 2nd factor, opt-in checkbox**; on use, it may **skip only the second factor for the
same subject + same method set** — never password/passkey, never a full login. **Revocable** by
the user (list + "forget this device") and forcibly on password change / credential removal /
"sign out all" (mirror Auth0's *Invalidate Remember Browser*); must **not** survive
`authn.sessions` revocation events. Audit
`authn.mfa.remember_device.{issued,used,revoked}`. Do not copy Keycloak's attribute-skip
(non-user-controlled, no audit) or Auth0's cookie-TTL-persistence coupling flaw.

---

## 6. R5 — Pitfalls & hardening

**Cookie prefixes.** OWASP: `__Host-` = no subdomain overwrite, no `Domain`, `Path=/`, `Secure` —
"**Recommended for session IDs**"; `__Secure-` is the weaker, domain-shareable variant (CSRF
sheet, *Using Cookies with Host Prefixes*; Session sheet, *Cookie Name Prefixes*). Zitadel
implements both (`PrefixSecure`/`PrefixHost`, `SetCookiePrefix`, and strips `Domain` under
`__Host-` — `.refs/zitadel/internal/api/http/cookie.go:12-15,90-95,144-153`) and applies `__Host-`
to its V1 CSRF cookie (`internal/api/ui/login/login.go:287`). Keycloak uses **neither** prefix
(relies on realm Path + host-only). **Reminder: `__Host-` mandates `Path=/`, so it's incompatible
with `/t/{slug}` scoping (see R1c).**

**Cookie tossing / subdomain risk in host-based multi-tenant mode.**
- OWASP CSRF sheet: naive double-submit is bypassable "via a vulnerable sibling subdomain, DNS
  takeover, or plaintext-HTTP cookie injection on a non-`__Host-` cookie"; SameSite is "scoped to
  the registrable domain, not the origin" — a hostile sibling host issues *same-site* requests
  your Lax cookies ride along on; also the CNAME warning on setting cookies for a whole domain.
- OWASP Session sheet: a permissive `Domain` enables fixation across apps on the domain; and
  Path isolation is weak — "any web application can set cookies for any path on that host";
  avoid reusing the same cookie name across paths/scopes.
- ⇒ For `{slug}.host` tenants, an untrusted sibling subdomain can (i) *send* same-site requests
  (our Origin check still blocks them — different origin) and (ii) *plant/overwrite* cookies
  unless `__Host-`. For path-mode tenants on one host, a correctly path-scoped
  (`/t/{slug}`) cookie is only overwritable by same-origin script (our own origin) — residual
  risk is XSS (which defeats all CSRF anyway).

**Logging/PII discipline.**
- OWASP Session sheet, *Logging Sessions Life Cycle*: "Record only selected header and parameter
  fields after excluding credentials and sensitive values … **Do not log raw session IDs** … It
  is recommended to log a **salted-hash of the session ID** instead".
- OWASP: session id value "must never include sensitive information or PII" (⇒ critique of
  Zitadel's `loginName`-bearing cookie).
- Keycloak precedent: default `quarkus.http.access-log.masked-cookies` =
  `AUTH_SESSION_ID,KC_AUTH_SESSION_HASH,KEYCLOAK_IDENTITY,KEYCLOAK_SESSION,KEYCLOAK_IDENTITY_LEGACY,KEYCLOAK_SESSION_LEGACY`
  (extendable) — `.refs/keycloak/quarkus/config-api/.../HttpAccessLogOptions.java:34-37`.
- Also: CSRF tokens "must not be leaked in the server logs or in the URL" (OWASP CSRF sheet) —
  same treatment for session tokens; never accept session ids from URL/query (OWASP: only
  cookies).

**Upstream CVEs/lessons.**
- **CVE-2025-12390** (Red Hat, verbatim): "a user can accidentally get access to another user's
  session if both use the same device and browser. This happens because Keycloak **sometimes
  reuses session identifiers and doesn't clean up properly during logout when browser cookies are
  missing**. As a result, one user may receive tokens that belong to another user." CVSS 6.0 —
  https://access.redhat.com/security/cve/CVE-2025-12390. ⇒ Lessons: (i) logout must work off the
  **server-side session** even when the cookie is absent/partial (don't key cleanup on cookie
  presence); (ii) never reuse session ids across users/browsers — strict session mode (never
  accept a client-supplied id you didn't generate; OWASP *Permissive and Strict Session
  Management*); (iii) always clear *all* cookie variants (Keycloak's `OLD_UNUSED_COOKIES` sweep,
  `CookieType.java:7-11` + `DefaultCookieProvider.java:127-131`).
- **CVE-2022-3916** (GHSA-97g8-xfvw-q4hg): Keycloak "session takeover with OIDC offline refresh
  tokens — reuse of session ids across root and user authentication sessions and a lack of root
  session validation" ⇒ keep auth-request/flow ids strictly separate from session ids and
  validate every id against its own store (your `authn.auth_requests` vs `authn.sessions` split
  already matches).
- **CVE-2026-97176** — "Keycloak step-up authentication bypass: essential `acr` requirement
  silently bypassed via Cookie authenticator; the cookie authenticator … reads the highest level
  that session [achieved]" — sources: SentinelOne vuln DB
  https://www.sentinelone.com/vulnerability-database/cve-2026-97176/ (**429 on fetch, search
  snippet only**), skycloak write-up, dev.to analysis; Red Hat Bugzilla 2539964 referenced
  (**unverified**). It matches the code path read (`CookieAuthenticator.java:78-90`,
  `getHighestAuthenticatedLevelFromPreviousAuthentication`). ⇒ Lesson: **compute ACR from the
  session's achieved AAL at evaluation time and compare against the client's requested
  `acr_values`/`max_age`; never let a carried-over level satisfy a stricter request**, and treat
  "essential acr" as deny-closed.
- **CVE-2025-3910** (GHSA-5jfq-x6xp-7rw2, verified): required-action circumvention ⇒ users could
  skip setting up 2FA (package `keycloak-services` < 26.2.2, CVSS 5.4, CWE-287) ⇒ step-up /
  required-action enforcement must live in the flow engine, not in UI-only gates.
- Also observed in-repo: Keycloak logs received cookie **names** at trace, not values
  (`DefaultCookieProvider.java:35-37`) — good pattern.

**→ Recommendation (R5):** (1) prefix policy — `__Host-` in host mode, documented incompatibility
with path mode; never `Domain`; (2) in host-based mode, treat sibling subdomains as untrusted:
keep the Origin check (they are cross-origin), forbid cookie `Domain`, and add `Sec-Fetch-Site`
rejection (R2) since subdomains are same-site; (3) logs: never raw session/remember-device tokens
— salted-hash for correlation (OWASP), mask in access logs (Keycloak pattern), no session ids in
URLs, no PII in cookie values; (4) anti-fixation invariants: strict mode (never accept
un-generated session ids), full cleanup on logout independent of cookie presence
(CVE-2025-12390), separate id namespaces for auth-request vs session vs remember-device
(CVE-2022-3916), deny-closed ACR evaluation (CVE-2026-97176), and `__Host-`/`__Secure-` prefix +
explicit SameSite everywhere.

---

## 7. Question → recommendation table (for `033`)

| Q | Recommendation for Asmita (design 033) |
|---|---|
| **R1a — payload** | Opaque CSPRNG session id (≥128 b; consider id+verifier split, verifier at rest as SHA-256) in an HttpOnly cookie; resolve `authn.sessions` server-side every request (indexed row read ⇒ immediate revocation; you already have revoke + reuse-eraser). No claims/PII in the cookie. Optional HMAC envelope = tamper-evidence only (Zitadel pattern), never a trust source. Reject self-contained-only (unrevocable) designs; Keycloak's signed cookie still does a server lookup (`AuthenticationManager.java:938-943`). |
| **R1b — flags/SameSite** | Explicit `HttpOnly; Secure; SameSite=Lax` (Kratos/Zitadel default & rationale). Not `Strict` (breaks RP→OP top-level redirects ⇒ SSO silently dead); not `None` (no iframe need — Keycloak only uses it for iframe/federation). Record Chromium's ~2-min Lax-POST quirk → CSRF rests on the Origin check, not Lax. |
| **R1c — scope** | Path mode: `Path=/t/{slug}` (Keycloak's per-realm path precedent `AuthenticationManager.java:921-925`), host-only (no `Domain`). Host mode: `Path=/` + **`__Host-`** prefix. Never `Domain`. State that `__Host-` (`Path=/` mandatory) and tenant-path scoping are mutually exclusive. |
| **R1d — expiry/fixation/logout** | Server authority: `expires_at` absolute + `idle_expires_at` sliding; cookie `Max-Age ≤ min(both)`, re-issued on activity (Kratos `RefreshCookie`), never extended from client input. Rotate cookie value at privilege boundaries (login creates a fresh row/value — already true). Logout = revoke row **and** `Max-Age=-1` with identical name/Path/host (both upstreams), `Clear-Site-Data` optional on sign-out-all; server invalidation must work with cookies missing (CVE-2025-12390). |
| **R2 — CSRF** | Origin/Referer verification stays the **primary** defence — OWASP explicitly allows it *only* under: absent/unparsable ⇒ **reject** (never skip), `Origin: null` rejected, full-origin match vs configured target origin, **zero mutating GETs** (lint-enforced), all unsafe methods covered. Add Fetch Metadata (Go ≥1.25 stdlib `CrossOriginProtection`, or manual `Sec-Fetch-Site` reject) as second layer. SameSite=Lax = defence-in-depth only ("not a replacement"). Synchronizer token **not** required while the above holds; adopt one only if we must tolerate Origin-stripping proxies (then session-bound HMAC, `__Host-`, regenerate on identity change). |
| **R3 — account surface** | One Kratos-style `IsAuthenticated` wrapper: session ⇒ handler, browser ⇒ 303 `login?return_to=`, JSON ⇒ 401 (`settings/handler.go:106-118`). Nav/route availability driven by feature flags from `tenantconfig.Effective` (Keycloak account-ui `Root.tsx:35`/`PageNav.tsx:63,110`). Sensitive actions gated by recency (`authenticated_at` window à la `IsPrivileged`) and/or achieved AAL, else re-auth with `return_to`; later surface OIDC `max_age`/`acr_values` (Okta/Keycloak). Ship sessions/devices + grants listing & revoke (Keycloak `SessionResource`, Kratos `listMySessions`; OWASP recommends user-visible session management). |
| **R4 — remember device** | Separate cookie (not the session cookie): opaque id / signed `{subject, methods, exp}`, `HttpOnly; Secure; SameSite=Lax`, host-only-or-tenant-path, **per-tenant keys (default off): idle 7 d / absolute 30 d** (Auth0 defaults). Server record bound to tenant+subject+methods; issued only after a successful 2nd factor, **opt-in**; skips **only** the 2nd factor (never password), only for same subject+method set. User-listable & revocable; force-revoked on password/credential change and sign-out-all (Auth0 *Invalidate Remember Browser*); audit `authn.mfa.remember_device.{issued,used,revoked}`. Avoid Keycloak-style attribute skips (no user control, no revocation) and Auth0's shared-TTL coupling. |
| **R5 — hardening** | `__Host-` where path allows; never `Domain`; sibling-subdomain modelled as untrusted (Origin check + `Sec-Fetch-Site` + prefixes). Logs: salted-hash session ids, never raw (OWASP), mask cookies in access logs (Keycloak `HttpAccessLogOptions:34-37`), no ids in URLs, no PII in cookie values. Invariants from CVEs: strict session mode (never accept un-generated ids), cookie-independent logout cleanup + sweep all variants (CVE-2025-12390), id-namespace separation for auth-request/session/device (CVE-2022-3916), deny-closed ACR evaluation at step-up (CVE-2026-97176), enforcement inside the flow engine (CVE-2025-3910). |

---

## 8. Confidence notes (what could not be verified)

1. **Keycloak clone version**: shallow pin `3c612ce` (2026-10-08) has no tags and version is
   injected at build time (`common/src/main/java/org/keycloak/common/Version.java:40`) — the
   CookieType/CookieScope APIs indicate a recent 26.x-era main, but **the exact release is
   unverified**. All cited behaviour exists at the pin.
2. **Okta remember-device details**: the authoritative KB (*How Device Token Works*) and Auth0's
   `auth0-mf` lifecycle support article are JS-rendered and did not render — TTL values, exact
   cookie attributes, and logout behaviour for Okta's `DT` rest on search snippets + community
   sources: **treat as partially verified**. Auth0 TTLs/settings are from official docs
   (verified). Whether RP-initiated logout clears Auth0's `auth0-mf` or Okta's `DT`:
   **unverified**.
3. **CVE-2026-97176**: no NVD/Red Hat page fetched successfully (NVD returned an empty shell;
   SentinelOne 429'd). Two secondary sources agree it concerns cookie-authenticator LoA/ACR
   bypass and it matches the pinned code path — **cite with care; confirm against NVD/Bugzilla
   before putting it in an ADR**.
4. **Zitadel login V2 CSRF**: no Origin/CSRF code found in `apps/login/src`; the note that
   Next.js server actions enforce origin checks is an **inference, unverified**. Zitadel V1
   login's `gorilla/csrf` usage is verified.
5. **Zitadel "v2 session cookie carries"**: verified via `apps/login/src/lib/cookies.ts` (name
   `sessions`, signed `{id, token, loginName, …}` entries) — but this is the **login UI** cookie;
   any separate OP-side cookie for console session persistence beyond this was not found (the
   searched `SetCookie` call sites are i18n/access-limit/user-agent only).
6. **Account-nav schema**: Keycloak's `fetchContentJson` content model (how nav items are
   declared/hidden beyond the `isVisible` flag) was not traced end-to-end; the flag-filtering
   behaviour at `Root.tsx:35`/`PageNav.tsx:63,110` is verified.
7. **OWASP statements** are quoted from the CheatSheetSeries `master` branch (fetched
   2026-11-04); anchors may shift with edits — pin a commit if the design doc needs durable
   quotes.
8. **Go 1.25 `CrossOriginProtection`** is cited via the OWASP cheat sheet's own reference
   (pkg.go.dev link) — pkg.go.dev was not fetched to confirm API details; verify the Go version
   in the repo before adopting it.
