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
                 # session completion via the Authorizer seam (amr/aal/acr) + AUM
                 # (no separate authz.go: the seam lives on Deps in handler.go,
                 #  as-built §12)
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
    Sessions   SessionResolver            // §8.1 #1 (deny-closed stub in prod)
    Requests   AuthRequestChecker         // §8.1 #4 (bind ceremony ↔ pending auth request)
    Effective  func(ctx context.Context) (tenantconfig.Effective, bool) // resolved config on ctx
    Log        *slog.Logger
}

// AuthRequestChecker is the narrow seam that binds a login ceremony to a live
// pending authorization request without the ceremony flow knowing the request
// store (§8.1 #4). opstorage satisfies it; production wiring is deny-closed when
// unset, exactly like SessionResolver.
type AuthRequestChecker interface {
    IsPending(ctx context.Context, tenant tenancy.Tenant, id string) (bool, error)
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
The session context is supplied by the injected **`SessionResolver`** seam (§8.1 #1): the handler reads
the subject + `auth_time` **only** from the resolver result (never request input, STRUCTURE rule 4); the
shipped production wiring is a deny-closed stub (`401 reauth_required`) until M2.5 installs the real
cookie/bearer middleware.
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
1. `id := body.authRequestID`; require `Deps.Requests.IsPending(ctx, tenant, id)` — a missing checker,
   false, or error ⇒ `400` (deny-closed). This is the **§8.1 #4** binding: the ceremony is tied to a
   live pending request for this tenant at begin.
2. If `body.subject == ""` → **discoverable**: `options, session := web.BeginDiscoverableLogin(
     WithLoginOrigin, WithUserVerification(uvPref))`; persist ceremony with `subject=""` **and
   `auth_request_id=id`**.
3. Else → **allow-list**: `creds := Store.CredentialsForSubject(...)`; if empty, still return a
   **dummy** allow-list (anti-oracle) but persist a ceremony with `subject=""` so finish cannot succeed
   for a nonexistent credential. Otherwise `BeginLogin(user, WithAllowedCredentials(descriptors), …)`.
   Either way the ceremony carries **`auth_request_id=id`**.
4. Return `options` JSON.

**Login finish** (`POST /webauthn/login/finish`):
1. `cer := TakeCeremony(...)` (kind=authentication, RP-ID-bound). **The auth-request id is taken from
   `cer.AuthRequestID`, never from the client** — a client-supplied id is ignored (§8.1 #4). If
   `cer.AuthRequestID == ""` ⇒ `400 invalid_request` (a ceremony that was not bound cannot complete).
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
   `1` (D7), and call the **widened** `Authorizer.SetAuthRequestAuthorized(ctx, tenant,
   cer.AuthRequestID, subject, amr, acr, aal, time.Now().UTC(), device)` with `amr = ["webauthn","hwk"]`
   (discoverable) or `["webauthn","swk"]` (allow-list) and `acr = "urn:asmita:aal2"|"...:aal1"`. The
   `aal` parameter is the **critic #1** change to the `023a` §7.8 seam (umbrella §8.1 #3).
6. `302` redirect to `h.deps.Callback(ctx, cer.AuthRequestID)` (same as `loginstub`).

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
4. **`modules/authn/authn.go`** — construct the deriver, the store, and the handler; pass the **same**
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

### 8.1 Decisions taken at build time (user, 2026-10-21)

1. **Enrolment subject resolution — `SessionResolver` seam now, middleware in M2.5 (user decision,
   2026-10-21).** §7.2 requires registration/removal to run under an **authenticated session** (subject
   + recent-auth `auth_time`), but the shipped code has **no session-in-request mechanism**: no
   cookie/bearer exists and `session.WithCurrentSessionID` is documented "Set by the M2.5 session
   middleware" (`session/store.go:119-121`); the self-service pages that carry a session are M2.5
   (UX.3 B5). `authn.auth_requests.auth_time` exists (`000001:53`) but the **session's** authentication
   instant is `authn.sessions.authenticated_at` (`000002`), not surfaced by `session.Session`. **Decision:**
   `026c` mints a small `SessionResolver` seam
   (`Resolve(ctx, r) (subject string, authTime time.Time, ok bool)`) carrying **only** the already-verified
   session context into the handler; the production wiring is a **deny-closed stub** (always `ok=false`
   ⇒ `401 reauth_required`), so enrolment is unreachable until M2.5 injects the real cookie/bearer
   middleware. It is exercised in tests via an injected resolver. `026c` reads the subject/auth-time
   **only** from the resolver result (never request input, STRUCTURE rule 4) and **never** touches the
   `authn.sessions` table directly (the resolver, owned by the session path, supplies both). This keeps
   M2.5's middleware ownership intact and delivers the whole ceremony + the exact seam M2.5 fills.
   No schema change is required: `authn.sessions.authenticated_at` already exists and is the recent-auth
   instant.

2. **`Session.AuthTime` is the seam's read-model surface (critic #6), not dead code.** The additional
   `authn.sessions.authenticated_at` column is already read into `session.Session.AuthTime`
   (`internal/session/store.go`); M2.5's real `SessionResolver` middleware reads exactly this field to
   supply the recent-auth instant. It is therefore implemented **now** as the load-bearing half of the
   §8.1 #1 seam and consumed by M2.5, not speculative.

3. **`026d` surface deferred beyond this increment.** `authn.webauthn.mds` (D6) stays a resolved,
   validated key with no runtime consumer — MDS is opt-in with **no** bundled dependency, so wiring a
   `metadata.Provider` is deferred to the deploy milestone (as `026d` §7.5 anticipates). Likewise
   `sign_count_policy` is resolved and the counter comparison (§7.4) is enforced in
   `TouchCredential`; any *clamped* counter policy remains unset by default. Recorded so the
   resolved-but-unconsumed keys are a documented posture, not dead code (critic #7).

4. **Ceremony ↔ auth-request binding (implementation critic #4; user resolved 2026-10-21 — option A,
   extensible).** `loginBegin` now validates `body.authRequestID` is a **live pending request for the
   tenant** through a narrow **`Deps.Requests AuthRequestChecker`** seam
   (`IsPending(ctx, tenant, id) (bool, error)`; deny-closed when unset, mirroring `SessionResolver`),
   and **persists the id on the ceremony row**. `loginFinish` uses the **ceremony's stored
   `AuthRequestID`** and **ignores** client input (a ceremony with an empty id cannot complete). This
   closes the client-chosen-id gap while keeping the ceremony flow independent of the auth-request
   store (a future store/flow swaps the `AuthRequestChecker` impl without touching ceremony code).
   `opstorage` satisfies the seam with its existing liveness predicate
   (`id AND expires_at > now() AND NOT done`); `cmd/asmita` injects it. **Schema:** `026b`'s
   `authn.webauthn_ceremonies` gains a nullable `auth_request_id text` (empty for registration
   ceremonies) — recorded in `026b` §7.5/§8 and implemented as an idempotent `ALTER TABLE ... ADD
   COLUMN IF NOT EXISTS` in migration `000003` (forward-only within the M2.3 design set; no prior
   deployment). **Built + verified 2026-10-21** (§11).

5. **`Manager.For(scope, eff)` keeps the `eff` parameter (implementation critic #8 — documented
   deviation, not silent).** `026a` §7.3 documents `For(scope, eff)` as "building the instance from
   `eff`", but the implementation bakes **only** RP-ID-derived fields into the memoised instance
   (RPID, display name, origins); the per-tenant ceremony posture is applied per ceremony from
   `PasskeyPolicy`, so `eff` is currently unused. This is a pre-existing inconsistency in the
   **approved** `026a` design, not introduced by `026c`; changing the signature would amend an
   approved sub-design, so it is recorded here rather than changed. The parameter is retained (not
   dead code): it is the documented seam a future per-tenant RP-derived field would read. No
   behavioural impact.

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
**2026-10-21 — VERIFY green.**
- `make check` → exit 0: build + vet + golangci-lint (0 issues, 13 modules) + module-boundary test
  (`boundary OK`) + unit tests all green.
- `make test-integration` → exit 0: all modules green, incl. `modules/authn/internal/webauthn`
  (ceremony + store suites).
- `026c` ceremony proofs (build tag `integration`, `descope/virtualwebauthn`): 15/15 PASS —
  discoverable round-trip (amr `webauthn,hwk`, `aal=2`, `acr=…:aal2`), allow-list login, UP-only
  `aal=1`/`acr=…:aal1`, challenge replay rejected, last-credential `remaining==0`, recent-auth gate
  (begin + removal ⇒ `401 reauth_required`), deny-closed no-tenant ⇒ `404`, **anti-oracle structural
  equality** (both envelopes carry a non-empty `allowCredentials`), cross-tenant isolation, sign-count
  never blocks.
- `026d` policy/audit proofs: `TestTouchCredentialAuditsAndCloneWarning` (authenticated ×2, clone_warning
  on non-increase only), `TestRegistrationFailedAudit`, `TestCredentialLimitEnforced` (cap under tx ⇒
  `ErrCredentialLimit`), `TestTouchCredentialMonotoneUV`, AAGUID/enum/policy unit tests — all PASS.

**2026-10-21 — §8.1 #4 build verified (same session).**
- Migration `000003` extended with the idempotent `ALTER TABLE authn.webauthn_ceremonies ADD COLUMN
  IF NOT EXISTS auth_request_id text NOT NULL DEFAULT ''`; authn schema **down → up → up replay** green
  (idempotent), column present.
- `make check` → exit 0; `make test-integration` → exit 0 (all modules).
- §8.1 #4 proofs (`integration`, focused `./internal/webauthn/` + `./internal/opstorage/`): ceremony
  suite green incl. new `TestCeremonyBeginRejectsNonPendingRequest` (non-pending id ⇒ `400`),
  `TestCeremonyFinishIgnoresClientAuthRequestID` (a client-supplied `?auth_request_id=req-attacker` is
  ignored; completion uses the ceremony-bound `req-bound`), `TestCeremonyFinishRejectsUnboundCeremony`
  (empty bound id ⇒ `400`, authorizer not called); `TestCeremonyDiscoverableRoundTrip` now asserts the
  authorizer receives the ceremony-bound id. `opstorage` `TestStorageIsPending` green (live ⇒ true;
  expired/unknown/done ⇒ false).

**2026-10-21 — second implementation-critic round applied; re-verified.**
- Corrections for findings #1–#9 (see §12) applied.
- `make check` → exit 0 (build + vet + golangci-lint 0 issues + `boundary OK (13 workspace modules)`
  + unit tests, incl. the new `internal/mount` route-wiring test).
- `make test-integration` → exit 0 (all modules; `modules/authn/internal/webauthn` +
  `internal/opstorage` green).
- New proofs green: `TestAuditTaxonomyExactFields` (§8 #10 exact audit fields, no secret leak);
  `TestHandlerDispatchesWebAuthnWithTenantContext` + `TestHandlerUnknownTenantDoesNotReachWebAuthn`
  (§8 #15 route wiring / deny-closed); `TestRemoveCredential` (now RP+subject scoped) and
  `TestCeremonyBeginRejectsNonPendingRequest` / `TestCeremonyFinishIgnoresClientAuthRequestID` /
  `TestCeremonyFinishRejectsUnboundCeremony` / `TestCeremonyDiscoverableRoundTrip` still green.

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

**Build-time decision (user, 2026-10-21).** §8.1 #1: enrolment subject/auth-time come from a
**`SessionResolver` seam** (production = deny-closed stub; M2.5 injects the real middleware); no schema
change (`authn.sessions.authenticated_at` is the recent-auth instant).

**Implementation critic (independent, 2026-10-21).** Verdict: **REWORK → corrections applied.**
- **#1/#2 (blocking)** anti-oracle begin returned a *discoverable* body (no `allowCredentials`) for a
  subject with no passkeys, so the JSON **shape** leaked account existence. Fixed: the unknown/empty
  branch now returns a well-formed **random allow-list** (`dummyCredential()`, 32 random bytes) via
  `BeginLogin`, and `TestCeremonyAntiOracleUnknownSubject` now asserts **structural equality** of the
  `publicKey` envelope (both carry a non-empty `allowCredentials`).
- **#3 (blocking)** the mandated audit rows were absent. Added in-tx audits: `authn.webauthn.authenticated`
  (login finish), `authn.webauthn.clone_warning` (counter non-increase, computed in `TouchCredential`
  as `prev > 0 && observed <= prev`, never blocking — §7.4), and `authn.webauthn.registration_failed`
  (finish failure). The `registered` payload now carries `credential_id`/`aaguid_name`/
  `backup_eligible`/`uv` (#9). Tests `TestTouchCredentialAuditsAndCloneWarning` +
  `TestRegistrationFailedAudit` added.
- **#5 (regression)** the `AUTHN_LOGIN_STUB` env parse had lost its error guard (a malformed value was
  silently defaulted). Restored: malformed ⇒ fatal boot error, per the package contract.
- **#7** conditional-UI hint implemented on the discoverable begin (`BeginDiscoverableMediatedLogin`
  with `mediation:"conditional"` when `authn.webauthn.conditional_ui` is true — §7.6).
- **#8** `credential_max` now re-checked **under the insert tx** (transaction-scoped advisory lock per
  subject ⇒ no begin/finish race); `ErrCredentialLimit` ⇒ `409 credential_limit`. Test
  `TestCredentialLimitEnforced` added.
- **#6/#11** `Session.AuthTime` and the `026c` §7.1 file list reconciled (§8.1 #2/#3); README status
  updated.
- **#4 (design-changing — escalated; resolved 2026-10-21, applied).** Original finding: `loginBegin`
  accepted any non-empty `auth_request_id` without checking it is a **live pending request for the
  tenant**, and `loginFinish` took the id from the client query/header — a verified assertion could bind
  to a **client-chosen** pending auth request. **User resolved (option A, extensible) and it is now
  built:** a narrow `Deps.Requests AuthRequestChecker` seam (`opstorage` satisfies it; deny-closed when
  unset, mirroring `SessionResolver`), `loginBegin` validates liveness and **persists the id on the
  ceremony row**, `loginFinish` uses `cer.AuthRequestID` and **ignores** client input (empty ⇒ `400`).
  `026b` §7.5 gains `authn.webauthn_ceremonies.auth_request_id` (idempotent `ALTER` in `000003`).

### Second implementation-critic round (independent, 2026-10-21 — after the §8.1 #4 build)
Verdict **APPROVED WITH CHANGES** (9 findings); all applied as in-scope:
- **#1 (major, docs)** `MILESTONES.md` stale "Open before close / option (B)" text corrected to the
  resolved option A + built status.
- **#2 (major)** the audit payloads did **not** carry the §7.8-documented fields. Fixed:
  `authenticated`/`clone_warning` now emit `credential_id` (the internal row id), and `removed` emits
  `credential_id` + `remaining`. New `TestAuditTaxonomyExactFields` asserts the exact fields and that
  no forbidden secret (`public_key`/`challenge`/`handle`/`secret`) leaks (§8 #10).
- **#3 (major)** the §8 #15 route-wiring proof was missing. Added
  `internal/mount/mount_test.go` (`TestHandlerDispatchesWebAuthnWithTenantContext`,
  `TestHandlerUnknownTenantDoesNotReachWebAuthn`) proving `mount.Deps.Handler()` seeds the tenant ctx
  before dispatching `/webauthn/*` and denies unknown tenants.
- **#4 (minor)** device-context building was duplicated with `loginstub`. Extracted the single owner
  `session.DeviceInputFrom`; both the login stub and the ceremony handler call it.
- **#5 (minor)** the policy `decode*`/`validateBool` helpers duplicated `internal/token`. Moved the
  decoders to their natural owner `libs/tenantconfig` (`Int`, `Decode*` adapters, `ValidateBool`);
  both `token` and `webauthn` now share them (removed the private copies).
- **#6 (minor, correctness)** `RemoveCredential` now scopes the `DELETE` by `rp_id`+`subject` (defence
  in depth) and computes `remaining` RP-correctly; signature widened to
  `RemoveCredential(ctx, t, rpID, subject, id)`.
- **#7 (minor, correctness)** reordered `loginFinish` so `SetAuthRequestAuthorized` completes **before**
  `TouchCredential`: a login that cannot complete its auth request must not commit the credential
  mutation or the `authenticated` audit.
- **#8 (minor)** `Manager.For(scope, eff)` unused `eff` — recorded as a documented deviation in §8.1 #5
  (a pre-existing inconsistency in approved `026a`), not silently changed.
- **#9 (minor, docs)** `026c` §7.6 step 4 stale path `cmd/asmita/authn.go` → `modules/authn/authn.go`.

## 13. Approval record
| Role | Name | Decision | Date | Note |
| --- | --- | --- | --- | --- |
| Author | opencode | drafted | 2026-10-20 | — |
| Reviewer | user | **APPROVED** | 2026-10-20 | design set approved; build may start |
