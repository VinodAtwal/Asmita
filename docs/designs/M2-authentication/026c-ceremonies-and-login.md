# D026c — Ceremonies & login integration (M2.3 sub-design)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M2.3 — Passkeys/WebAuthn (issue #__) |
| **Author / date** | opencode, 2026-10-20 |
| **Approved by / date** | — |
| **Parent** | [`026-passkeys-webauthn.md`](026-passkeys-webauthn.md) — §5 shared decisions are normative |
| **Consumed by** | `M2.5` (renders the ceremony contracts), `M2.7` (audits), `M2.8` (drill) |

## Why

**Problem.** `016` mounted a **stub** login surface (`internal/loginstub`) that checks no credential;
`023` gave that completion path a real session (`SetAuthRequestAuthorized`). What is missing is the
**ceremony**: the browser-facing begin/finish pair that actually verifies a WebAuthn assertion and, on
success, completes the pending auth request into a session with the right `amr`/`aal`/`acr`. Without
it, nothing can log in, and the "enroll → login round-trip" M2.3 *Done when* is unmet. The hard parts
are security-shaped: the challenge must be bound to `tenant_id + user_id + rp_id`, ceremony state must
be server-side and single-use, discoverable login must resolve a user **handle** safely, and every
ceremony must land on exactly the same session-completion seam M2.2 already hardened.

**Value.** This sub-design is the **engine of the factor**: it turns the store (`026b`) and the scope
(`026a`) into something a browser can drive, and it wires the result into the existing session model so
AAL/AMR reflect the passkey. It is what M2.5 renders and M2.7 audits, and it is the direct proof of the
Part 3 gate ("OIDC login round-trip with passkey"). It also defines the **anti-oracle** ceremony
surface that keeps username enumeration out of the login path.

**Criticality & priority.** **Critical, now.** Blast radius if wrong: challenge bleed between
ceremonies/tenants, a discoverable-login handle-confusion bypass, or a session created without the
verified-UV AAL — all authentication-correctness failures. Hard prerequisite for the Part 3 proof gate
and for `M2.5`. **Task id + Depends → Done when:** `026c` · `026a`,`026b` → enroll → login round-trip
(discoverable + allow-list) completes a session with `amr=["webauthn",…]` and AAL from verified UV;
unknown-user and no-credential paths are indistinguishable. Product work, now.

## 0. Preconditions
Parent `026` §0/§5. Specifically: `mount.Deps.Login` exists and dispatch happens on
`Issuer.LoginPath(slug)`; **tenant context is seeded only in `mount.Deps.Handler()`**
(`issuer.WithTenant` + `libs/tenantconfig.WithEffective`) — so the passkey handler is wired through
that same `Handler()` (§7.6, critic #3); `loginstub.Authorizer` (= `opstorage.Storage`) exposes
`SetAuthRequestAuthorized(ctx, tenant, id, subject, amr, acr, authTime, device)` which mints the session
(023a §7.8) — **M2.3 widens it with an explicit `aal int`** (critic #1, umbrella §8.1 #3);
`session.SessionInput`/`session.Parse`/`session.ClientIP` build the device context;
`issuer.LoginURL(slug, authRequestID)` builds the redirect; `026a`'s `Deriver`/`Manager` and `026b`'s
`PasskeyStore` exist.

## 1. Scope
**In:** the `internal/webauthn` handler: begin/finish registration, begin/finish authentication
(discoverable **and** allow-list), step-up, list/remove; challenge binding + ceremony persistence;
session completion (amr/aal/acr/auth_method); route registration + `mount` wiring; JSON contract for
M2.5; anti-oracle behaviour; `amr` vocabulary. **Out:** policy values (`026d`), the rendered pages
(`M2.5`), the re-enrolment prompt *page* (M2.5 renders it; the *trigger* is here/`026d`).

## 2. Fit in the global picture
One owner (`modules/authn`), new `internal/webauthn/handler.go` + `flows.go`, mounted by `authn.OPRoutes`
under `/webauthn/*` (path mode prefixed `/t/{tenant}/webauthn/*` — though path mode is deny-closed for
WebAuthn, see `026a`). It **reuses** `loginstub.Authorizer` (the same interface, not a new one) so the
session path is identical to the password path. The library types stay inside `internal/webauthn` (D12).

## 3. Options considered

### 3.1 Login flow shape
| Option | Trade-off |
| --- | --- |
| Replace `loginstub` with a WebAuthn-only login surface | Rejected: M2.5 owns the real multi-factor login surface; M2.3 must **compose** with it, not replace it. |
| **Add `/webauthn/*` as a factor endpoint set the (M2.5) login page calls** — chosen | Clean composition: the login page (password/passkey/USERNAME-less) drives these endpoints; M2.3 delivers the factor, M2.5 delivers the page. |

### 3.2 Session completion
| Option | Trade-off |
| --- | --- |
| New session API in `internal/webauthn` | Rejected: duplicates the hardened M2.2 path; risks divergence. |
| **Call the existing `SetAuthRequestAuthorized` with passkey `amr`/`acr`** — chosen, **but the seam must carry `aal` explicitly** (critic #1) | One session path; `023b`–`023d` rotation/revocation/logout all apply unchanged. **Constraint:** the shipped seam has no `aal` parameter and derives it from `len(amr)` (`opstorage/authrequest.go` `aalFromAMR`), so a 2-element WebAuthn `amr` would always record `aal=2`. M2.3 must **widen the seam to take `aal int`** and **add `acr` to `authn.sessions`** (umbrella §8.1 #3, touches APPROVED `023a` §7.8). |
| Encode AAL in `amr` length (e.g. UP-only ⇒ `["webauthn"]`) | Rejected: conflates factor *count* with assurance *level*; breaks the `hwk`/`swk` vocabulary and mislabels a UV-failing passkey. |

### 3.3 Discoverable vs allow-list
| Option | Trade-off |
| --- | --- |
| Discoverable (username-less) only | Best UX, but no path for step-up on a known user or for non-discoverable credentials. |
| Allow-list only | Defeats the passkey UX (`026d` D8). |
| **Both, chosen per flow** — chosen | Passkey (discoverable) for primary login; allow-list for step-up/known-user and for tenants that allow non-resident credentials. |

### 3.4 `amr` value
| Option | Trade-off |
| --- | --- |
| `["webauthn"]` | Accurate but loses the discoverable/non-discoverable distinction. |
| **`["webauthn","hwk"]` for discoverable, `["webauthn","swk"]` for allow-list** — chosen | Preserves the FIDO `hwk`/`swk` distinction for audit/policy; matches `023e`'s AMR vocabulary style. |

## 4. Reasoning & best practices
- **Bind the ceremony**: at begin, mint a challenge, build `SessionData` via the library, persist it
  with `rp_id` + `subject` (+ kind) and a 5-minute expiry; at finish, `TakeCeremony` (single-use) and
  pass the exact `SessionData` back to the library. Never accept client-supplied `SessionData`.
- **Origin binding**: pass `WithRegistrationOrigin(scope.Origin)` / `WithLoginOrigin(scope.Origin)` so a
  response captured at another origin cannot complete the ceremony.
- **Discoverable finish**: use `FinishPasskeyLogin` with a handler that resolves `(rpID, rawID/userHandle)`
  → subject via the store, and **rejects** if the credential's stored `rp_id`/`user_id` does not match
  the handle being asserted (prevents handle confusion).
- **Anti-oracle**: for allow-list begin with an unknown user, still return a well-formed challenge (a
  random credential allow-list) so timing/shape do not reveal existence; finish for a
  nonexistent credential returns a generic failure.
- **AAL/AMR**: `amr` per §3.4; `auth_method="webauthn"`; `acr`/`aal` = `2` iff the assertion's
  `UserVerified` (verified UV) is true, else `1` (D7). Pass the built `session.SessionInput` device.
- **Last credential warning**: `RemoveCredential` returning `remaining==0` triggers the re-enrolment /
  recovery affordance (M2.5 renders; the API returns the flag).

## 5. Standards adherence
- **WebAuthn L2/L3** begin/finish semantics, `mediation: "conditional"` (Q11, `026d`), `credProps`.
- **library API** (v0.18.2): `BeginRegistration`/`FinishRegistration`, `BeginDiscoverableLogin`/
  `FinishPasskeyLogin`, `BeginLogin`/`FinishLogin`, `CreateCredential`/`ValidateLogin`,
  `WithAllowedCredentials`, `WithLoginAuthorizeUVInitialization` (research §1; pkg.go.dev v0.18.2).
- **NIST 800-63B**: AAL from verified UV; `amr` records the factor.
- **STRUCTURE rules 3/4/7**: session+audit one tx; tenant from verified context; deny-closed.

## 6. Attack vectors
| Vector | Mitigation |
| --- | --- |
| Challenge replay | Single-use `TakeCeremony`; expiry; RP-ID-bound (`026b`) |
| Cross-tenant ceremony | Tenant on ctx from verified resolution; store RLS; RP-ID check |
| Handle confusion at discoverable finish | Resolve handle→(rpID,subject); reject mismatch; credential must belong to same subject |
| Origin substitution | `With*Origin` + `RPOrigins=[scope.Origin]` |
| Username enumeration | Anti-oracle begin (well-formed dummy allow-list); uniform finish errors |
| Session fixation | No auto-login on recovery (`026d` D9); session minted only via `SetAuthRequestAuthorized` |
| Unverified-UV passkey counted as MFA | AAL from verified flag only; `mfa.passkey.uv` default `required` |
| Ceremony DoS (orphan rows) | TTL 5m + reaper; bounded begin rate per tenant (reuse gateway limits) |

## 7. Detailed design

### 7.1 Package layout (new files)
```
modules/authn/internal/webauthn/
  handler.go     # http.Handler for /webauthn/*  (dispatch + JSON contract)
  flows.go       # begin/finish registration + authentication (discoverable + allow-list)
  authz.go       # session completion via loginstub.Authorizer (amr/aal/acr)
  handler_test.go
```

### 7.2 Handler & routes
```go
// Handler serves the WebAuthn factor endpoints. It is mounted by authn.OPRoutes
// under /webauthn/* (or /t/{tenant}/webauthn/* in path mode, which is disabled).
type Handler struct { /* deriver, manager, store, authorizer, log */ }

type Deps struct {
    Deriver    *Deriver                   // 026a
    Manager    *Manager                   // 026a
    Store      *PasskeyStore              // 026b
    Authorizer Authorizer                 // == loginstub.Authorizer (SetAuthRequestAuthorized)
    Effective  func(ctx context.Context) (tenantconfig.Effective, bool) // resolved config on ctx
    Log        *slog.Logger
}

func NewHandler(d Deps) *Handler
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) // POST-only below
```
Endpoints (all `POST`, JSON in/out; tenant + slug from `issuer` ctx):

| Path (subdomain suffix) | Purpose |
| --- | --- |
| `/webauthn/registration/begin` | begin enrolment for the **current session's** subject |
| `/webauthn/registration/finish` | finish enrolment → `SaveCredential` |
| `/webauthn/login/begin` | begin authentication for a pending `authRequestID` (discoverable if no username, allow-list if `subject` given) |
| `/webauthn/login/finish` | finish authentication → session completion + redirect to `Callback(id)` |
| `/webauthn/credentials` | list (GET) — `contract.PasskeyReader` |
| `/webauthn/credentials/{id}` | remove (DELETE) |

Registration begin/finish require an **authenticated session** (self-service enrolment, UX.2 A8)
**and a recent-auth window** (critic #10, OWASP §8(k)): the session's `auth_time` must be within
`authn.webauthn.recent_auth_window` (default `10m`, `0` disables) — otherwise `401 reauth_required`
and the client re-runs a factor. The **same gate** applies to `DELETE /webauthn/credentials/{id}`
(adding *or* removing a passkey is security-sensitive). `login/*` operate on a pending auth request and
are unauthenticated by design (they *are* the login).
The client receives the library's `*protocol.CredentialCreation` / `*protocol.CredentialAssertion` JSON
verbatim (the browser-side glue is M2.5's `@simplewebauthn/browser` usage per research §1).

### 7.3 Flows (exact sequence)

**Registration begin** (`POST /webauthn/registration/begin`):
1. Resolve scope via `Deriver.Derive(slug)`; if `ErrWebAuthnDisabled` → `404`.
2. Read `eff` from ctx; build `web := Manager.For(scope, eff)`.
3. `handle, _ := Store.EnsureUserHandle(ctx, tenant, scope.RPID, subject)` (subject from the session).
4. `user := webauthn.User{ID: handle, Name: subject, DisplayName: subject}`.
5. `options, session, err := web.BeginRegistration(user,
     webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
     webauthn.WithAuthenticatorSelection(sel),         // UV per D7, attachment any
     webauthn.WithConveyancePreference(attPref),        // none default (D6)
     webauthn.WithRegistrationOrigin(scope.Origin),
     webauthn.WithExclusions(existingDescriptors))`    // prevent duplicate enrollment
6. Persist `session` (`PutCeremony`, kind=registration, rp_id, subject) and return `options` JSON.

**Registration finish** (`POST /webauthn/registration/finish`):
1. `cer, err := Store.TakeCeremony(ctx, tenant, scope.RPID, "registration", challengeFromClientOrSession)`;
   `ErrNoCeremony` → `400 invalid_request`.
2. `cred, err := web.FinishRegistration(user, cer.SessionData, r)` (library validates origin/RP ID/
   challenge/attestation); failure → audit `registration_failed`, generic `400`.
3. `Store.SaveCredential(ctx, tenant, scope.RPID, subject, cred)` (in-tx audit `webauthn.registered`).
4. `200 {"id": …}`.

**Login begin** (`POST /webauthn/login/begin`):
1. `id := body.authRequestID` (must be a live pending request for this tenant).
2. If `body.subject == ""` → **discoverable**: `options, session := web.BeginDiscoverableLogin(
     WithLoginOrigin, WithUserVerification(uvPref))`; persist ceremony with `subject=""`.
3. Else → **allow-list**: `creds := Store.CredentialsForSubject(...)`; if empty, still return a
   **dummy** allow-list (anti-oracle) but persist a ceremony with `subject=""` so finish cannot succeed
   for a nonexistent credential. Otherwise `BeginLogin(user, WithAllowedCredentials(descriptors), …)`.
4. Return `options` JSON.

**Login finish** (`POST /webauthn/login/finish`):
1. `cer := TakeCeremony(...)` (kind=authentication, RP-ID-bound).
2. Discoverable: `subject, cred, err := web.FinishPasskeyLogin(func(rawID, userHandle []byte) (user, error) {
       s, err := Store.SubjectByHandle(ctx, tenant, rpID, userHandle)
       if err != nil { return nil, err }
       c, cs, err := Store.CredentialByID(ctx, tenant, rpID, rawID)
       if err != nil || cs != s { return nil, errSubjectMismatch }
       return user(s), nil
   }, cer.SessionData, r)`.
3. Allow-list: `cred, err := web.FinishLogin(user(subject), cer.SessionData, r)` (with
   `WithLoginAuthorizeUVInitialization` so `Flags.UserVerified` may advance — critic #8).
4. `Store.TouchCredential(...)` writes back counter/flags (D5) using
   `Flags.UpdateWithUVInitialization` so `user_verified` is monotone; if the counter did not increase
   → audit `webauthn.clone_warning` (never blocks).
5. Build device (`session.SessionInput`), compute `aal := 2` **iff `cred.Flags.UserVerified`** else
   `1` (D7), and call the **widened** `Authorizer.SetAuthRequestAuthorized(ctx, tenant, id, subject,
   amr, acr, aal, time.Now().UTC(), device)` with `amr = ["webauthn","hwk"]` (discoverable) or
   `["webauthn","swk"]` (allow-list) and `acr = "urn:asmita:aal2"|"...:aal1"`. The `aal` parameter is
   the **critic #1** change to the `023a` §7.8 seam (umbrella §8.1 #3).
6. `302` redirect to `h.deps.Callback(ctx, id)` (same as `loginstub`).

### 7.4 Origin/RP-ID binding recap
Every begin passes `With*Origin(scope.Origin)`; `RPOrigins` contains exactly `[scope.Origin]` (`026a`);
finish therefore rejects a response collected at another origin or under another RP ID. This is the
concrete enforcement of D1/D3.

### 7.5 Step-up (used by `M3.3`/`M2.4` later)
An authenticated session can request `POST /webauthn/login/begin` with `subject` = its own subject and
`intent:"step_up"`; finish re-authorizes the **same** pending request with the passkey factor added to
`amr` and `aal` raised. (M2.4 owns the *policy* that demands step-up; M2.3 provides the mechanism.)

### 7.6 Wiring (`cmd/asmita` + `mount`) — exact mechanism (critic #3)
The `/webauthn/*` routes **must** be served through `mount.Deps.Handler()` because that is the **only**
place `issuer.WithTenant(...)` (the tenant context RLS depends on) is seeded, and the only place
`tree.ResolveBySlug` runs. A separate gateway route for `/webauthn/*` would bypass tenant seeding and
fail RLS. Exact changes:

1. **`internal/mount/mount.go`** — add a field to `Deps`:
   ```go
   // WebAuthn serves the passkey factor endpoints (/webauthn/*). Optional; nil
   // when the deployment cannot scope credentials per tenant (026a deny-closed).
   WebAuthn http.Handler
   ```
   and a branch in `Handler()` **before** the engine fallback (so the tenant ctx is already seeded):
   ```go
   if d.WebAuthn != nil && strings.HasPrefix(r.URL.Path, "/webauthn/") {
       d.WebAuthn.ServeHTTP(w, r)
       return
   }
   ```
   (`strings` is already imported.) Because `Handler()` seeds tenant ctx, `issuer.TenantFromContext`
   and `tenantconfig.WithEffective` are available to the passkey handler exactly as to `Login`.
2. **`internal/mount/mount.go` `Routes()`** — unchanged (the same `/*` /`/t/{tenant}/*` wildcard
   carries the new branch). No new gateway route.
3. **`modules/authn/authn.go`** — `OPRoutes` gains a `WebAuthn *webauthn.Deps` argument; when
   `WebAuthn != nil && deriver.Enabled()`, build `webauthn.NewHandler(*deps)` and set
   `mount.Deps.WebAuthn` on the value it already returns. When disabled, leave it nil (deny-closed).
4. **`cmd/asmita/authn.go`** — construct the deriver, the store, and the handler; pass the **same**
   `loginstub.Authorizer` value the login stub uses (one session path). Plumb
   `AUTHN_WEBAUTHN_DEV_RPID` (dev-only, `026a`).
5. **Path mode** — since `Routes()` uses `/t/{tenant}/*`, the branch still fires for
   `/t/{tenant}/webauthn/*`; but `Deriver.Enabled()==false` in path mode, so the handler is never
   wired and `/webauthn/*` 404s (deny-closed, D1).

### 7.7 Ceremony-state lifetime on upgrade (in-flight drain)
Because the library changes `SessionData` encoding across releases, a deployment that upgrades
`go-webauthn` must let in-flight ceremonies expire (≤ 5 min) or invalidate the ceremony table; this is
a documented upgrade note (research §2, `026` §4.1). Add it to `STRUCTURE.md` §5 beside the pin.

### 7.8 Same-change docs
`modules/authn/README.md` (endpoints + amr); parent `026`/this doc + HTML companions.

## 8. Test plan (enumerated — every assertion)
Using **`descope/virtualwebauthn`** in-process (research §10, Q12):
1. **Enrol → login round-trip (discoverable)**: register a virtual authenticator, then authenticate
   username-less; a session is created with `amr=["webauthn","hwk"]`, `auth_method="webauthn"`, and
   `aal=2` (virtual authenticator sets UV).
2. **Allow-list login**: register, then begin with `subject`; finish; `amr=["webauthn","swk"]`.
3. **UP-only → AAL1**: a virtual authenticator configured UV=false ⇒ `aal=1`, `acr="…:aal1"`.
4. **Tenant isolation**: a credential registered under tenant A cannot finish a ceremony begun under
   tenant B (`ErrNoCeremony` or library RP-ID/origin mismatch).
5. **Wrong origin**: finish with a response carrying a different origin ⇒ rejected.
6. **Challenge replay**: reuse a consumed challenge ⇒ `ErrNoCeremony`.
7. **Handle confusion**: discoverable finish where the asserted handle resolves to a different subject
   than the credential ⇒ rejected (`errSubjectMismatch`).
8. **Anti-oracle**: begin with an unknown `subject` returns a well-formed options body and the same
   status/shape as a known subject (assert structural equality of the JSON envelope).
9. **Sign-count risk signal**: a non-increasing counter on finish ⇒ `webauthn.clone_warning` audited,
   `200` (never blocked); `TouchCredential` persisted the new counter.
10. **uvInitialized monotonicity**: a later login with UV=false after a UV=true registration does not
    clear `user_verified`.
11. **Last-credential removal**: removing the only credential returns `remaining==0` + re-enrol flag.
12. **Disabled deployment**: path mode ⇒ `/webauthn/*` `404` and the login page omits the affordance.
13. **Deny-closed**: missing/unknown tenant ⇒ `404` (never falls through to a default tenant).
14. **Widened seam / AAL (critic #1)**: a UV-verified assertion records `aal=2`; a **UP-only**
    assertion with a 2-element `amr` records `aal=1` (proving AAL no longer derives from `len(amr)`);
    `authn.sessions.acr` is populated.
15. **Route wiring (critic #3)**: `POST /webauthn/login/begin` reaches the handler with tenant ctx
    seeded (`issuer.TenantFromContext` ok) — i.e. it was dispatched through `mount.Deps.Handler()`.
16. **Recent-auth (critic #10)**: registration begin with a session whose `auth_time` is outside the
    window ⇒ `401 reauth_required`; inside ⇒ proceeds. Same for credential removal.
17. **Opt-in browser E2E** (build-tagged, skipped by default): CDP virtual authenticator drives the
    real `navigator.credentials` path against a running dev server (research §10).

## 9. Verify commands
```
export PATH="$PATH:$(go env GOPATH)/bin"
go test ./modules/authn/... -race
make test-integration        # -p 1 (includes two-tenant ceremony isolation)
make check
# opt-in browser E2E:
go test -tags webauthn_e2e ./modules/authn/internal/webauthn/...
```

## 10. Consequences & rollback
**Consequences.** A real login factor; `/webauthn/*` routes; `amr` gains `webauthn`/`hwk`/`swk`; the
session-completion seam is exercised by passkeys. **Rollback.** Unwire the routes in `OPRoutes` (one
commit) and drop `000003`; existing sessions/paths are untouched.

## 11. Verify record
_Not started (design stage)._

## 12. Grill verdict
**Round 1 (self-grill, 2026-10-20).** Verdict: **APPROVED**. Ceremony state server-side + single-use +
RP-ID-bound (D3); origin binding via `With*Origin`; anti-oracle begin; AAL from **verified** UV only;
discoverable finish rejects handle/credential subject mismatch; session minted only through the M2.2
seam. Option names verified against v0.18.2 (persisted `*` → `026b` instead of client-held). Seam:
**explicitly sealed** — one WebAuthn implementation, no second consumer (rule 10).
**Round 2 (`design-critic`, 2026-10-20).** Verdict: **REWORK** — findings applied:
- **#1 (blocking)** session completion now passes an **explicit `aal`** through a **widened
  `SetAuthRequestAuthorized` seam** + `acr` on `authn.sessions`; §3.2 option set + §7.3 step 5 updated;
  raised as umbrella §8.1 #3 (touches APPROVED `023a` §7.8).
- **#3 (blocking)** §7.6 rewritten with the **exact** mechanism: `mount.Deps.WebAuthn` field + a
  `/webauthn/` branch **inside `Handler()`** (the only place tenant ctx is seeded); no new gateway
  route; path mode stays deny-closed.
- **#8 (minor)** `FinishLogin` with `WithLoginAuthorizeUVInitialization` +
  `Flags.UpdateWithUVInitialization` named.
- **#10 (minor)** recent-auth gate added on registration + credential removal (§7.2), with the
  `authn.webauthn.recent_auth_window` key.
Tests #14–#16 added. No unresolved findings for this sub-design.

## 13. Approval record
| Role | Name | Decision | Date | Note |
| --- | --- | --- | --- | --- |
| Author | opencode | drafted | 2026-10-20 | — |
| Reviewer | user | **APPROVED** | 2026-10-20 | design set approved; build may start |
