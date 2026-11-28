# D023c — Revocation & logout (M2.2 sub-design)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M2.2 — Sessions & tokens (issue #79) |
| **Author / date** | opencode, 2026-10-17 |
| **Approved by / date** | user, 2026-10-17 |
| **Parent** | [`023-sessions-and-tokens.md`](023-sessions-and-tokens.md) — §5 shared decisions are normative |
| **Builds on** | `016` §7.4 (`/revoke` `RevokeToken`, `/end_session` mount), `023a` (`session_clients`, `clients.backchannel_logout_uri`), `023b` (eraser calls session end) |

## Why
**Problem.** `016` mounted `/revoke` and `/end_session` but the OP cannot actually end a session:
`opstorage.TerminateSession` is a **`return nil` stub** (`token.go:228`), so RP-initiated
`/end_session` validates the request, does nothing, and redirects — a *silently failing sign-out*. There
is no "sign out everywhere", no per-device revoke, no propagation to relying parties, and `RevokeToken`
revokes **one row** without cascading to the access tokens of the same grant. The approved `022b` B8/B9
surfaces ("revoke session", "revoke all other sessions", "revoke app access") have no engine.
**Value.** This is the *revocation half* of M2.2 and the only way "all-sessions logout" becomes true;
it gives an operator a real incident lever and the user a real security posture, and it is what `M3.3`'s
deny-closed PEP relies on. **Criticality & priority:** critical, now — blast radius if absent is a
stolen device that stays logged in and a "sign out" that lies. **Task id + Depends → Done when:** `023c`
· `023a`,`023b` → user revoke/all-others + RP-initiated + back-channel logout proven end-to-end.

## 0. Preconditions
Parent §5; `023a` (`session_clients`, `clients.backchannel_logout_uri`); `023b` (session end is the
eraser's terminal action).

**Frozen engine facts (verified at `zitadel/oidc v3.51.14`):**
- **RP-initiated logout is already mounted** at `end_session` (`op/op.go:155`, handler `op/EndSession`),
  GET **and** POST. `op.EndSession` calls, in order: `CanTerminateSessionFromRequest.TerminateSessionFromRequest(ctx, session)`
  **if implemented**, else `Storage.TerminateSession(ctx, userID, clientID)`; then `http.Redirect` to the
  returned URI. `op.EndSessionRequest` carries `UserID`, `ClientID`, `IDTokenHintClaims`
  (**incl. `SessionID`/`sid`**), `RedirectURI` (already validated against `post_logout_uris`), `LogoutHint`.
- `op.Config` exposes `BackChannelLogoutSupported` / `BackChannelLogoutSessionSupported` booleans that
  are surfaced verbatim in discovery (`op/discovery.go:66,99`).
- `oidc.NewLogoutTokenClaims(issuer, subject, audience, exp, jwtID, sessionID, skew)` exists and stamps
  `events = {"http://schemas.openid.net/event/backchannel-logout": {}}` — we mint with the engine's own
  claims type.
- Discovery `end_session_endpoint` is emitted automatically; no config needed.
- The `sid` claim is **not** set by the engine on id_tokens (`op.CreateIDToken` never sets
  `SessionID`); it is inert unless we populate it. The **userinfo-from-request** hook
  `CanSetUserinfoFromRequest` is called **only** from `CreateIDToken` (`op/token.go:247`) — the correct
  place to add `sid` to the id_token without leaking it into the userinfo endpoint.

## 1. Scope
**In:** implement `TerminateSession` + `TerminateSessionFromRequest`; add `sid` to id_tokens; OP→RP
**back-channel logout** (signed `logout_token`, bounded retries, audit); RFC 7009 `/revoke` cascade
(refresh → access within the grant); the **user/admin session-revocation operations** behind the
`023a` `SessionWriter` contract (revoke one, revoke all others, revoke grant); Global-Token-Revocation
**seam**; discovery flags.
**Out:** the B8/B9 **pages** (`M2.5`); authN **events/outbox** (`M2.7`); front-channel logout
(intentionally omitted — third-party-cookie blocking, research Axis 3); the GTG **endpoint** (seam only).

## 2. Fit in the global picture
All in `modules/authn` (`internal/opstorage` + `internal/provider` — the two packages already allowed to
import the engine, firewall preserved). `M2.5` renders B8/B9 against the `023a` contract; `M2.7` converts
these audit rows into events; `M3.3` consumes revocability.

## 3. Options considered

| Decision | Options | Chosen | Why |
| --- | --- | --- | --- |
| Logout propagation | (a) RFC 7009 only · (b) RP-initiated only · (c) **back-channel (+RP-initiated+7009)** · (d) front-channel iframe | **(c)** — Q2 = A | (a)/(b) can't reach RPs; (d) is broken by cookie blocking |
| `sid` vs `sub` in `logout_token` | (a) **`sub` + `sid` (session-scoped)** · (b) `sub` only | **(a)** | precise per-session termination; advertise `backchannel_logout_session_supported=true`; requires us to add `sid` to id_tokens (we can, via the id-token-only hook) |
| User logout token scope | (a) revoke **session-bound** tokens incl. `offline_access` · (b) preserve `offline_access` | **(a)** (recommended) | "sign out" must mean signed out; a surviving `offline_access` token is exactly what a user does not expect. **DECIDED 2026-10-17 (parent §8.1 #2): revoke it.** |
| Back-channel delivery | (a) outbox-backed · (b) **inline bounded retries** · (c) fire-and-forget | **(b)** | no `authn` outbox until `M2.7` (§5.5); bounded goroutine retries + audit give durability evidence without pre-empting the event contract |
| Eraser entry point | (a) duplicate logic in `023c` · (b) **`023b` eraser calls `023a` `Store.End*`** | **(b)** | one containment path |

## 4. Reasoning & best practices
Every modern platform converged on **back-channel as primary** OP→RP propagation (Keycloak, Okta,
Auth0, Zitadel); the research note (Axis 3) is explicit that the four mechanisms are **separate seams**,
not one "logout feature". RP-initiated logout is already mounted by the engine — the failure is ours
(the stub). Sending `sid` makes termination precise and matches the `sid`-in-logout-token requirement.
The GTG draft (`global_token_revocation_endpoint`, `sub_id` + private-key JWT) is the forward-looking
**security-tool** seam; we reserve it rather than invent a bespoke endpoint, and we keep the
user-logout vs admin-revocation semantics distinct.

## 5. Standards adherence
OIDC RP-Initiated Logout 1.0 (`id_token_hint`, `client_id`↔`azp`, `post_logout_redirect_uri` allow-list,
`state`); OIDC Back-Channel Logout 1.0 (signed `logout_token`: same key family as id_token, `aud` =
client, `sub` **and** `sid`, `iat`/`exp` short, `jti`, `events`, **no `nonce`**, POST, 200/204 expected);
RFC 7009 (client-auth, unknown token ⇒ 200, cascade refresh→access); RFC 9700 §4.14.1 (revoke at the AS).
Honest gap: no front-channel (documented); GTG endpoint not shipped (seam only).

## 6. Attack vectors
| # | Vector | Mitigation |
| --- | --- | --- |
| 1 | SSRF via `backchannel_logout_uri` | only **registered** URIs are ever posted to; https required (env-gated loopback exception for dev); explicit timeout; **no redirect following**; **resolved IP must be public** (loopback/private/link-local/ULA blocked, re-checked per dial); response body discarded; audit on failure |
| 2 | Forged `/end_session` | `id_token_hint` signature verified by the engine; `client_id` must equal `azp`; `post_logout_redirect_uri` must be registered (engine) |
| 3 | Cross-client logout by another RP | back-channel `logout_token` is `aud` = the specific client; only that RP acts |
| 4 | Revoking someone else's session | all writes are owner-scoped in the contract (`subject` from the verified session) + RLS `FORCE` |
| 5 | Logout storm / amplification | bounded retries per client (3), no unbounded goroutines; failures audited, not retried forever |
| 6 | `logout_token` replay at the RP | short `exp` (≤ 5 min) + unique `jti`; `nonce` omitted (spec forbids) |
| 7 | Timing/`sid` leakage | `sid` is an opaque uuidv7, added only to the id_token (owner-only), never to userinfo/introspection |
| 8 | Partial revoke leaves access token live | `/revoke` cascades refresh→access **in one tx**; JWT ATs ⇒ `jwt_denylist` insert (`023d`) |

## 7. Detailed design

### 7.1 Package layout
```
modules/authn/internal/opstorage/logout.go   // TerminateSession + TerminateSessionFromRequest; /revoke cascade
modules/authn/internal/opstorage/sessionops.go // SessionWriter impl (revoke one / all-others / grant) + GTG seam
modules/authn/internal/provider/logout.go    // back-channel fan-out: mint logout_token, POST, retries, audit
modules/authn/internal/provider/logout_test.go
modules/authn/internal/opstorage/logout_test.go
```
`provider/logout.go` is where `oidc`/`crypto` (engine subpackages) are legal under the firewall; it takes
`*opstorage.Storage` (already wired in `provider.New`).

> **Notifier seam (critic M6, 2026-10-17).** The eraser (`023b`, in `opstorage`) and the `SessionWriter`
> ops also end sessions, so they too must trigger the fan-out — but they live in `opstorage`, which
> **cannot** import `internal/provider` (provider imports opstorage; that would be an import cycle, and
> the firewall keeps engine types in provider). Resolve it with a narrow interface **declared by the
> consumer** (`opstorage`) and **implemented by** `provider`:
> ```go
> // modules/authn/internal/opstorage/session.go (declared here, implemented in provider/logout.go)
> type SessionEndNotifier interface {
>     // SessionEnded enqueues best-effort back-channel logout for the session's client members.
>     // MUST be non-blocking and MUST NOT be called before the ending tx commits.
>     SessionEnded(ctx context.Context, tenant, sessionID, subject string)
> }
> ```
> `opstorage.Storage` holds an optional `Notifier SessionEndNotifier` (nil ⇒ no fan-out, log once);
> `provider.New` sets it. `provider/logout.go` owns the retry goroutines and audit. This keeps the
> containment path (`023b` §7.5) free of provider imports and testable with a fake notifier.

### 7.2 `sid` on id_tokens (enables back-channel)
Implement the optional `CanSetUserinfoFromRequest` on `opstorage.Storage`:
```go
func (s *Storage) SetUserinfoFromRequest(ctx context.Context, ui *oidc.UserInfo, req op.IDTokenRequest, scopes []string) error {
    sid, err := s.sessionIDForAuthRequest(ctx, req)   // looks up authn.sessions by the login's session
    if err != nil || sid == "" { return nil }          // absent ⇒ no sid (pre-M2.2 / non-session login)
    if ui.Claims == nil { ui.Claims = map[string]any{} }
    ui.Claims["sid"] = sid
    return nil
}
```
Called only from `CreateIDToken`, so `sid` lands in the **id_token only**. Set
`op.Config.BackChannelLogoutSupported = true` and `BackChannelLogoutSessionSupported = true` in
`provider.New` so discovery advertises both.

> **Correction (critic mn-6, round 2 — 2026-10-17).** The `CreateIDToken` call to
> `CanSetUserinfoFromRequest` sits inside `else if len(scopes) > 0` **after** the engine strips
> profile/email/address/phone (`op/token.go:233-255`, `removeUserinfoScopes`). A request whose scopes
> reduce to empty after stripping therefore **never** reaches the hook and gets **no `sid`** — a silent
> back-channel-logout failure for that client. Mitigation: this is a known engine precondition; the
> provider must **not** rely on `sid` alone — back-channel fan-out targets `session_clients`
> membership (§7.4), so a client that requested no userinfo scopes still receives `logout_token` keyed
> by `sid`, and the id_token it already holds carries `sid` (the engine sets it whenever the hook is
> reached). Document the precondition; test 1 asserts the scopes-present path and the fan-out test
> (`023c` §8 test 11) covers delivery independent of the id_token hint.

> **Correction (critic mn-8, round 2 — 2026-10-17).** `sessionIDForAuthRequest(ctx, req)` /
> `sessionIDFromRequest(req)` (`023d` §7.3) must resolve the session from our own stored row: on the
> **code** grant from `authn.auth_requests.session_id`, and on the **refresh** grant from
> `opstorage.refreshTokenRow`, which therefore **gains a `session_id` field** (`opstorage/models.go`).
> `op.TokenRequest`/`op.IDTokenRequest` expose no request id, so a type assertion to our row is
> required; state it explicitly rather than an undefined helper.

> **Correction (critic round-3 M4, 2026-10-17; amended round-4 MAJOR-1; param widened round-5
> MAJOR-1).** Both helpers are now **defined**, not placeholders. `opstorage/helpers.go`:
> ```go
> // sessionIDForAuthRequest resolves the session for the current grant. Signature is fixed. The
> // parameter is op.TokenRequest (not op.IDTokenRequest): the engine's CanGetPrivateClaimsFromRequest
> // hook hands over an op.TokenRequest (op/storage.go:157), and op.TokenRequest (op/token.go:17-21) is
> // a subset of op.IDTokenRequest (op/token.go:192-198) — so a TokenRequest value is NOT assignable to
> // an IDTokenRequest parameter. op.IDTokenRequest (the userinfo-hook type) IS assignable to
> // op.TokenRequest, so both call sites compile. The helper only type-switches on our own rows.
> func (s *Storage) sessionIDForAuthRequest(_ context.Context, req op.TokenRequest) (string, error) {
>     switch r := req.(type) {
>     case *refreshTokenRow:                       // refresh grant (023b) — our own row
>         return r.sessionID, nil
>     case *authRequestRow:                        // code grant — session_id set in SetAuthRequestAuthorized (023a §7.8)
>         return r.sessionID, nil
>     default:                                     // pre-M2.2 / non-session login
>         return "", nil
>     }
> }
> ```
> `023d` §7.3's `sessionIDFromRequest(req)` **is this same function** (renamed call, one implementation):
> `func sessionIDFromRequest(s *Storage, ctx context.Context, req op.TokenRequest) (string, error)
> { return s.sessionIDForAuthRequest(ctx, req) }`. **Round-4 MAJOR-1:** the auth-request variant is
> `*authRequestRow` (`opstorage/models.go:120`), **not** `*AuthRequest` (a non-existent type — the
> round-3 text was a compile error / impossible type-switch case). Both `authRequestRow` and
> `refreshTokenRow` gain the `sessionID string` field, and the field must be **added to every scan
> site**. The column is **nullable** — `session_id` is `NULL` on pre-M2.2 / session-less rows (`023a`
> adds it as `text`; `023b` §7.7 preserves the `session_id IS NULL` branch) — so each `SELECT` must
> `COALESCE` it, or pgx errors scanning `NULL` into a `string`: `authRequestRow` → `authRequestColumns`
> gains `COALESCE(session_id, '') AS session_id` (with `scanAuthRequest`, `opstorage/authrequest.go:23-40`);
> `refreshTokenRow` → the `SELECT id, client_id, subject, auth_time, scopes, audience, amr, expiration`
> in `TokenRequestByRefreshToken` (`opstorage/token.go:150-153`) gains
> `COALESCE(session_id, '') AS session_id` + the `&r.sessionID` Scan arg. Both read the `session_id`
> column; the empty string means "no session" (the `default`/absent case above).

### 7.3 Ending a session is containment (one tx)
`/end_session` and the `SessionWriter` ops (§7.6) share one helper that ends the session row **and**
contains its tokens in the **caller's** tx (it never commits, audits, or notifies itself). The `023b`
§7.5 eraser **mirrors this shape** (denylist-first containment in one tx) but keeps its own inline body:
its `family_grant` denylist is scope-filtered by subject+client, not by `session_id`, so it cannot call
`endSessionTx`:
```go
// endSessionTx ends ONE session and contains its tokens, inside the caller's tx (no commit here).
func (s *Storage) endSessionTx(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, sid, subject, reason string) error {
    // 1. JWT ATs FIRST — the SELECT must observe rows before the access_tokens UPDATE,
    //    else `AND NOT revoked` matches zero (023b §7.5 MJ-6 ordering).
    //    Only token_type='jwt' rows have a meaningful jti; opaque rows carry none.
    exec(`INSERT INTO authn.jwt_denylist (tenant_id, region, jti, subject, expires_at, reason)
          SELECT tenant_id, region, id, subject, expiration, $3
            FROM authn.access_tokens
           WHERE tenant_id=$1 AND session_id=$2 AND token_type='jwt'
             AND NOT revoked AND expiration > now()
          ON CONFLICT (tenant_id, jti) DO NOTHING`, t.ID, sid, reason)
    // 2. Revoke the session's live tokens (opstorage owns these two tables).
    exec(`UPDATE authn.refresh_tokens SET revoked=true
           WHERE tenant_id=$1 AND session_id=$2 AND NOT revoked`, t.ID, sid)
    exec(`UPDATE authn.access_tokens  SET revoked=true
           WHERE tenant_id=$1 AND session_id=$2 AND NOT revoked`, t.ID, sid)
    // 3. Session row itself — owned by internal/session.Store (023a §7.6); joins this tx.
    return s.sessions.End(ctx, tx, sid, reason)
}
```
For the no-`sid` branch (end all the subject's sessions) the same three token statements run
`WHERE subject=$2` instead of `session_id=$2` — identical shape to the `023b` §7.5 eraser's `all_user`
block — followed by `s.sessions.EndAllForSubject(ctx, tx, subject, reason)`, which returns the ended
ids so the caller can fan out per session after commit.

`endSessionTx` is **idempotent**: the `NOT revoked` predicates and the `ON CONFLICT DO NOTHING`
denylist insert make replays no-ops, and `Store.End` only flips still-active rows. The **caller** owns
the audit row, the commit, and the **post-commit** `Notifier.SessionEnded` (§7.4) — this is why the
helper must not commit.

### 7.3b RP-initiated logout (`/end_session`)
Implement `TerminateSessionFromRequest` (preferred; full `sid` + redirect control):
```go
// signature MUST match op.CanTerminateSessionFromRequest verbatim:
//   TerminateSessionFromRequest(ctx context.Context, endSessionRequest *EndSessionRequest) (string, error)
// (pointer, not value — otherwise the method does not satisfy the interface and the engine
//  silently falls back to TerminateSession).
func (s *Storage) TerminateSessionFromRequest(ctx context.Context, req *op.EndSessionRequest) (string, error) {
    // req.UserID, req.ClientID, req.IDTokenHintClaims (nil when no id_token_hint was sent), req.RedirectURI
    tx, t := begin()
    var ended []string
    if sid := sidFromHint(req.IDTokenHintClaims); sid != "" {
        if err := s.endSessionTx(ctx, tx, t, sid, req.UserID, "logout"); err != nil { return "", err }
        ended = []string{sid}
    } else {
        ids, err := s.endAllForSubjectTx(ctx, tx, t, req.UserID, "logout")  // containment (subject-wide) + EndAllForSubject
        if err != nil { return "", err }
        ended = ids
    }
    audit "authn.session.ended" {reason: "logout", client_id, sid?}       // same tx
    if err := tx.Commit(ctx); err != nil { return "", err }
    for _, id := range ended { s.Notifier.SessionEnded(ctx, t.ID, id, req.UserID) }  // AFTER commit (§7.4); t.ID, not t (the interface takes tenant string)
    return req.RedirectURI, nil      // engine already validated the allow-list + appends state
}

// endAllForSubjectTx = the three token statements above with WHERE subject=$2, then
// s.sessions.EndAllForSubject(ctx, tx, subject, reason); returns the ended session ids.

// sidFromHint guards the nil *oidc.IDTokenClaims (ValidateEndSessionRequest only sets
// IDTokenHintClaims when id_token_hint is present — session.go:75-87).
func sidFromHint(c *oidc.IDTokenClaims) string {
    if c == nil {
        return ""
    }
    return c.SessionID
}
```
> **Round-5 MAJOR-2 (previously missing).** Earlier drafts ended only the session row here, leaking the
> opaque access token (valid up to `access_ttl`) and the JWT access token (up to the 5 m cap) for the
> whole outage window after logout — and failed §8 test 10 and `023d` threat vector 2 ("deny-list
> insert on **every** session end/revoke"). The containment is now explicit in `endSessionTx` above;
> the notifier fires only after the commit succeeds.

> **Correction (critic B3/B4, 2026-10-17).** Two defects fixed against the verified engine source
> (`zitadel/oidc v3.51.14`): **(B3)** the signature must take `*op.EndSessionRequest`
> (`storage.go:175`, `session.go:47` passes a `*EndSessionRequest`) — a value receiver silently fails
> the `CanTerminateSessionFromRequest` assertion and the OP falls back to the stub `TerminateSession`;
> **(B4)** `req.IDTokenHintClaims` is a `*oidc.IDTokenClaims` that is **nil when no `id_token_hint`**
> is sent (`session.go:75-87`), so the bare `req.IDTokenHintClaims.SessionID` would nil-panic — hence
> `sidFromHint`. Test plan item 3 covers the no-hint path.
`TerminateSession(userID, clientID)` (fallback, no `sid`) ends the user's sessions **for that client**
(its `session_clients` membership per session) and is kept because the engine calls it when the richer
interface is absent — we implement both, the richer one wins.

### 7.4 Back-channel logout fan-out (OP → RP)
Invoked only through `SessionEndNotifier.SessionEnded` (§7.1) **after** the ending tx commits — the
logout handler, the `SessionWriter` ops, and the `023b` eraser all call the same interface; the
implementation below lives in `provider/logout.go`.
```
On any session end (user logout, session revoke, all-others, admin/all-user eraser):
  members := SELECT client_id FROM authn.session_clients WHERE tenant_id=$t AND session_id=$sid
  for each client_id in members:
     if clients.backchannel_logout_uri IS NULL -> skip (audit "authn.logout.skipped" {reason:"no_endpoint"})
     if not https and not (AUTHN_LOGOUT_ALLOW_INSECURE=1 and host is loopback/private) -> skip (audit "authn.logout.skipped" {reason:"insecure_uri"})
     claims := oidc.NewLogoutTokenClaims(issuer, subject, [client_id], now+5m, ids.New(), sid, skew)
     tok    := crypto.Sign(claims, SignerFromKey(storage.SigningKey(ctx)))   // same key as id_token
      POST backchannel_logout_uri: logout_token=<tok>, Content-Type application/x-www-form-urlencoded
        - http.Client{Timeout: 3s, CheckRedirect: return http.ErrUseLastResponse}   // no redirects
        - DialContext: resolve host, reject any non-public IP (loopback/private/link-local/ULA/metadata;
          re-checked at dial to defeat DNS rebinding — critic M7), then dial the vetted IP
        - 2xx expected (200/204); body discarded
     on non-2xx/err: retry ≤ 3 with backoff (1s, 4s, 16s) in a bounded goroutine, then
        audit "authn.logout.delivery_failed" {client_id, sid, status}
     success -> audit "authn.logout.delivered" {client_id, sid}
```
**Ordering:** the session/token revocation commits **first** (security); fan-out runs **after** commit
(propagation is best-effort). The fan-out goroutine uses `context.WithoutCancel` + a hard timeout so a
slow RP never blocks the logout response.

### 7.5 RFC 7009 `/revoke` cascade
The engine's `Revoke` handler (`op/token_revocation.go:47`) passes the **raw** presented refresh value
to `GetRefreshTokenInfo`, then forwards that method's **second return value** as the token to revoke:
`userID, tokenID, err := revoker.Storage().GetRefreshTokenInfo(...)` (`token_revocation.go:47`) →
`token = tokenID` (`:55`) → `RevokeToken(ctx, token, subject, clientID)` (`:67`), and the interface
contract says "tokenOrTokenID will be the refresh token, **not its ID**" (`op/storage.go:58`). Because
M2.2 stores only the token's `sha256` hex as `authn.refresh_tokens.id` (parent §8.1 #1, `023b`
§0/§7.3), the existing `GetRefreshTokenInfo` (`opstorage/token.go:166`, `WHERE id = $1`, returns
`return subject, token, nil`) matches nothing and returns the raw value → `RevokeToken` matches nothing
→ **silent no-op that still returns 200** (RFC 7009 §2.2).

**Fix (critic BL-1 → BL-2, round 3):** `GetRefreshTokenInfo` must (a) hash the presented value
**once** (`tid := sha256Hex(presentedValue)`), (b) look up `WHERE id = tid`, and (c) **return `tid` as
its second value** (not the raw value), so `RevokeToken`'s existing `refresh_tokens WHERE id = $1`
matches. It must **not** blanket-hash inside `RevokeToken`: on the opaque-access-token decrypt path the
engine passes a genuine `access_tokens.id` (a uuidv7), and `RevokeToken` must keep taking it verbatim.
So the hashing boundary is exactly `GetRefreshTokenInfo` (refresh values in) — the same place
`TokenRequestByRefreshToken` hashes (`023b` §7.3) — with the important difference that
`GetRefreshTokenInfo` returns the **id**, whereas `TokenRequestByRefreshToken` returns a
`refreshTokenRow`.

With that fixed, `RevokeToken` (existing, `token.go:193`) gains a cascade in the same tx: revoking a
**refresh** token also revokes every **access** token of the same `(subject, client_id)` issued under
the same `session_id`; revoking an **access** token also inserts a `jwt_denylist` row when the token
was JWT (`023d`). Unknown token stays a 200 no-op (RFC 7009 §2.2); only real revocations are audited.

> **Correction (critic BL-1, round 2 — 2026-10-17).** Under the §8.1 #1 hashing decision, hashing was
> specified for the refresh *grant* lookup only; `/revoke` (`GetRefreshTokenInfo`) was left on the raw
> value and would silently no-op. `GetRefreshTokenInfo` now hashes the presented value before
> `WHERE id = …`. Test 4 asserts a revoked refresh value can no longer rotate.

> **Correction (critic BL-2, round 3 — 2026-10-17).** The round-2 fix specified only the WHERE clause;
> the engine consumes the method's **return** value as the token to revoke (`storage.go:58`), so it must
> return the **hash (`tid`)**, not the raw value — otherwise the silent no-op persists. Hashing stays
> confined to `GetRefreshTokenInfo`; `RevokeToken` receives access-token ids verbatim on the decrypt path.

> **Correction (critic mn-1/B1, round 2/3 — 2026-10-17; amended round-4 BLOCKER-1).** Store calls are
> **tenant-free** — `store.End(ctx, tx, id, reason)` — the tenant is resolved from the verified context
> inside the store (`023a` §7.6); the `tx` is threaded so the session write joins the caller's
> transaction (round-4 BLOCKER-1). The round-2 note that claimed a `$t` argument was an over-correction
> and is retracted; the round-3 note that dropped `tx` was also incomplete.

### 7.6 User/admin revocation operations (`SessionWriter`, behind B8/B9)
Implemented by `internal/opstorage` (it owns token revocation + fan-out; `023a` §7.6). Each op opens
**one** `tx` (`tenancy.Begin`), performs the session + token writes on it, commits, then fans out.
```go
// tx opened by the op (self-owned), threaded into every Store/token write on that tx.
func (w *writer) Revoke(ctx context.Context, subject, sessionID string) error           // owner check; endSessionTx(ctx, tx, t, id, subject, "revoked") (§7.3 = session + its tokens + JWT denylist); commit; fan-out
func (w *writer) RevokeAllOthers(ctx context.Context, subject, currentSessionID string) error   // Store.EndOtherSessions(ctx, tx, subject, currentSessionID, "revoked") + revoke those sessions' tokens + denylist on tx; keep current; commit; fan-out
func (w *writer) RevokeGrant(ctx context.Context, subject, clientID string) error       // grants.revoked=true on tx; revoke all (subject,client) tokens on tx (+ denylist the JWT ATs); commit; fan-out that client only
```
- Every op resolves `subject` from the **verified session context**, never from request input, and is
  RLS-scoped; a session id belonging to another subject/tenant is a no-op + audit.
- `RevokeGrant` is B9 "revoke app access"; it removes the client from every session's
  `session_clients` membership so future logouts stop notifying it.
- **Offline-access nuance (DECIDED 2026-10-17, parent §8.1 #2 — revoke it):** user logout **and**
  grant revoke also revoke `offline_access` refresh tokens (a surviving offline token after "sign out"
  is surprising). Admin/security (eraser, GTG) revoke everything unconditionally.
- **Global-Token-Revocation seam:** define
  ```go
  // modules/authn/contract/globalrevoke.go
  type GlobalRevoker interface { RevokeAllForSubject(ctx context.Context, subject string) error }
  ```
  with the `all_user` eraser body as the default implementation; the GTG **endpoint**
  (`global_token_revocation_endpoint`, `sub_id`+private-key JWT) is a later task that merely wires this
  interface. Nothing calls it over HTTP in M2.2.

### 7.7 Open questions (for the grills / user)
1. **`offline_access` on user logout** — **DECIDED 2026-10-17** (parent §8.1 #2): **revoke it** (option (a) above).
2. **Back-channel retries without an outbox** — recommended: bounded in-process retries + audit now,
   and `M2.7` reuses them via the outbox. Alternative: block `023c` on the `authn` outbox (would deny
   Q2 = A for M2.2). **Landed in `034a` (M2.7), shape A (`034a` Q-A3):** the seven post-commit
   notify sites now append `authn.v1.logout.deliver` rows **pre-commit**, with two recorded
   deviations — the skip-leg `authn.logout.skipped` audit moved **in-tx**, and the
   `SessionEndNotifier`/`SetNotifier` seam **replaced** by the relay's `LogoutDeliverer`
   (`034a` §3.6/§8 Q-A3).
3. **Insecure (http) `backchannel_logout_uri` for dev/loopback — DECIDED 2026-10-17:** default **off**
   (https required); `AUTHN_LOGOUT_ALLOW_INSECURE=1` permits http **only for loopback/private hosts**.
   Non-loopback is always https, and all URIs must resolve to a public IP (M7 guard) except the
   env-gated loopback case.

### 7.8 Same-change docs
`modules/authn/README.md` (endpoints `/end_session` semantics, back-channel, `AUTHN_LOGOUT_*` env),
`023a` DDL cross-reference, `docs/STRUCTURE.md` (no new dep).

## 8. Test plan (enumerated)
Unit:
1. `SetUserinfoFromRequest` adds `sid` only when the login has a session; absent session ⇒ no claim
   (no error); claim never appears in `SetUserinfoFromScopes` (userinfo endpoint) output.
2. Logout-token claims: `aud=[client_id]`, `sub` **and** `sid` present, `events` member present,
   `nonce` absent, `exp-iat ≤ 5m`, unique `jti`, signed with the tenant's id_token key.
3. `TerminateSessionFromRequest` with a `sid` ends exactly that session; without a hint ends all of the
   user's sessions; the returned redirect equals the validated `post_logout_redirect_uri`.
4. `/revoke` cascade revokes the grant's access tokens in the same tx; unknown token ⇒ no error, no audit.
   **A refresh value that was previously revoked can no longer be used to rotate (BL-1: hashed lookup).**
5. `RevokeAllOthers` keeps the current session live and ends every other.
6. `RevokeGrant` flips `grants.revoked`, revokes `(subject,client)` tokens, removes `session_clients`
   membership; does not touch other clients.
7. Owner scoping: revoking a session id owned by another subject is a no-op + audit (no cross-tenant
   effect under RLS).
8. Fan-out skips clients with no `backchannel_logout_uri` (audit `authn.logout.skipped{reason:"no_endpoint"}`)
   and non-https URIs unless `AUTHN_LOGOUT_ALLOW_INSECURE=1` (`reason:"insecure_uri"`).
9. Delivery retries exactly 3× with the specified backoff then audits `delivery_failed`; a 204 is a
   success; redirects are **not** followed (a 302 is a failure, not chased).
Integration (`-tags=integration`):
10. `TestEndSessionRPInitiated` — full flow: login → `/end_session?id_token_hint=…&post_logout_redirect_uri=…`
    → 302 to the registered URI, session ended, tokens revoked, `authn.session.ended` audit row.
11. `TestBackChannelLogoutDelivered` — a local httptest RP registered with `backchannel_logout_uri`
    receives a valid `logout_token` whose signature verifies against JWKS and whose `sid` matches the
    id_token's `sid`; a failing RP is retried then audited.
12. `TestRevokeCascadeAndDenylist` — `/revoke` on a refresh token kills its access tokens; a JWT access
    token gets a `jwt_denylist` row and introspects `active:false` (ties to `023d`).
13. `TestAdminRevokeAllForUser` — `GlobalRevoker` implementation ends all sessions + revokes all tokens
    for the subject, audited.

### 8.1 Implementation deviations (recorded at close, 2026-10-20)

Everything below preserves the approved behaviours and contracts; each item is a named
implementation choice the spec left open or a literal correction, recorded per AGENTS.md.

| # | Deviation | Why |
| --- | --- | --- |
| D1 | **`provider.Config.SupportedSignAlgs []string` added**; `provider.New` appends `op.WithIDTokenHintVerifierOpts(op.WithSupportedIDTokenHintSigningAlgorithms(...))` when non-empty (`authn.go` passes `keystore.SupportedAlgs()`). | The engine's `IDTokenHintVerifier` defaults `SupportedSignAlgs` to **nil**, so `IDTokenHintClaims` was always nil and §6 #2's hint validation could never run. Without this the whole `id_token_hint` path is dead code. |
| D2 | **`logoutFanout` depends on a narrow consumer-declared `logoutStore` interface** (`LogoutTargets`, `SigningKey`, `RecordAuthnAudit`; satisfied by `*opstorage.Storage`) instead of the concrete type. | Keeps the fan-out unit-testable without a database and keeps the provider's dependency surface minimal (STRUCTURE §2.5: consumer-declared interfaces). |
| D3 | `sessionIDFromRequest` **is not introduced**; the §7.2 helper keeps the single name `sessionIDForAuthRequest` (the design's alias was a naming convenience only). | One implementation, one name; the design's signature/behaviour is unchanged. |
| D4 | **Audit action names** as shipped: RP-/back-channel-initiated logout path audits `authn.session.logout`; a refused revocation audits `authn.session.revoke_denied`; fan-out audits `authn.logout.skipped` / `authn.logout.delivered` / `authn.logout.delivery_failed` (§8 #8/#9 reasons carried in the payload). | The doc named the shapes but not every action string; the enum above is now the contract. |
| D5 | E2e coverage of the **https-only** back-channel guard uses `AllowInsecureLogout: true` (env `AUTHN_LOGOUT_ALLOW_INSECURE`) so the loopback `httptest` RP (`http://127.0.0.1`) is reachable; the secure path (insecure URIs refused) is asserted in the provider unit test. | The guard must be exercised in both directions; §8 #8 keeps the refusal unit-tested. |
| D6 | §8 #12 is **split**: the `/revoke`-cascade half is covered here; the JWT half (a denylisted jti introspecting `active:false`) is covered by `023d` §8 #9 (`TestJWTRevocationEndToEnd`) because the JWT path only exists there. | Avoids asserting a JWT behaviour in the sub-design that defines it. |
| D7 | Two additional e2e tests live in `cmd/asmita` (§8 #10 `TestEndSessionRPInitiated`, §8 #11 `TestBackChannelLogoutDelivered`) rather than in `modules/authn`, reading `audit.audit_log` through the **owner** pool. | The full flow needs the real gateway mount + JWKS discovery, and the login roles have no grant on schema `audit`. |

## 9. Verify commands
```
make check
make test-integration
```
Record exit status + result in §11.

## 10. Consequences & rollback
Replaces a silent stub with real logout (behaviour change: `/end_session` now terminates + notifies);
adds outbound HTTP (watch: firewall/egress policy in prod, timeouts, no redirects) and one background
retry path. Rollback: revert `TerminateSession*` to the stub and set the discovery flags false — RP-
initiated logout becomes a redirect-only sign-out again and no `logout_token` is emitted; sessions/tokens
remain revocable through the contract (`M2.5`). No schema rollback needed beyond `000002.down`.

## 11. Verify record

**Verified 2026-10-20** (opencode, M2.2 build closeout; after the independent `implementation-critic` round — verdict *APPROVED WITH CHANGES*, all in-scope corrections applied).

| Command | Result |
| --- | --- |
| `make check` | **exit 0**, all packages green |
| `make test-integration` (`-tags=integration -p 1`) | **exit 0**, all packages green |

Evidence against the §8 plan:

| §8 # | Test | Result |
| --- | --- | --- |
| 1 | `TestSetUserinfoFromRequestAddsSid`, `...NoSessionNoClaim`, `TestSetUserinfoFromScopesHasNoSid` | pass (unit) |
| 2 | `TestLogoutTokenClaims` (unit, `internal/provider/logout_test.go`) | pass |
| 3 | `TestTerminateSessionFromRequestSid`, `TestTerminateSessionFromRequestNoHint` | pass (unit) |
| 4 | `TestRevokeCascadeAndDenylist`, `TestRevokeJWTAccessTouchesDenylist` (unit, `logout_test.go`); `TestSessionIDForAuthRequestRefresh`, `TestSessionIDForAuthRequestUnknownType` (unit) | pass |
| 5 | `TestSessionWriterRevokeAllOthers`, `TestSessionWriterRevokeGrant`, `TestSessionWriterRevokeOwnerScoping` (+integration, `internal/opstorage/logout_integration_test.go`) | pass |
| 6 | `TestAdminRevokeAllForUser` (`contract.GlobalRevoker`, +integration) | pass |
| 7 | `TestLogoutAllowedURI` (https-only; `AllowInsecureLogout` loopback opt-in) | pass (unit) |
| 8 | `TestLogoutDeliverOutcomes`, `TestLogoutSkipReasons`, `TestLogoutDialGuard` | pass (unit) |
| 9 | fan-out outcome audits `authn.logout.{skipped,delivered,delivery_failed}` | pass (unit) |
| 10 | `TestEndSessionRPInitiated` (e2e, `cmd/asmita/logout_integration_test.go`, +integration) | pass |
| 11 | `TestBackChannelLogoutDelivered` (e2e, `cmd/asmita`, +integration) | pass |
| 12 | `/revoke` half: `TestRevokeCascadeAndDenylist`; **JWT half → `023d` §8 #9** | pass / see note |

**Deviations:** see §8.1 (D1 `SupportedSignAlgs`, D2 `logoutStore` seam, D3 no
`sessionIDFromRequest` alias, D4 audit action names, D5 e2e insecure-logout opt-in, D6 §8 #12 split,
D7 e2e tests live in `cmd/asmita` and read audit via the owner pool).

## 12. Grill verdict
Round 1 `design-critic` = REWORK; see `023` §9. Fixes applied here: **B3** (`TerminateSessionFromRequest`
must take `*op.EndSessionRequest` — pointer, §7.3), **B4** (nil-guard `req.IDTokenHintClaims` — no
`id_token_hint` ⇒ nil `*oidc.IDTokenClaims`, §7.3), **M6** (`SessionEndNotifier` seam,
§7.1), **M7** (SSRF public-IP dial guard, §6/§7.4), **M4** (fan-out after commit, §7.4). Remaining open
items were parent §8.1 — **all resolved 2026-10-17.**

Round 2 `design-critic` = REWORK; see `023` §9 (round-2). Fixes applied here: **BL-1** (`GetRefreshTokenInfo`
must `sha256Hex` the presented refresh value before `WHERE id = …`, else `/revoke` silently no-ops —
§7.5), **mn-2** (`authn.logout.skipped{reason}` audit shape — §7.4/§8 test 8). New test: revoked
refresh value cannot rotate (§8 test 4). *(The round-2 `store.End(ctx,$t,id,reason)` arity note is
retracted — see round 3.)*

Round 3 `design-critic` = REWORK; see `023` §9 (round-3). Fixes applied here: **BL-2**
(`GetRefreshTokenInfo` must **return the hash (`tid`)**, not the raw value, because the engine forwards
its return value into `RevokeToken` — `storage.go:58`; §7.5), **B1** (Store-call arity reverts to
tenant-free `store.End(ctx, id, reason)` — §7.3/§7.5/§7.6; the round-2 `$t` form was an
over-correction), **M4** (`sessionIDForAuthRequest`/`sessionIDFromRequest` given concrete signatures +
bodies — §7.2), **m5** (`RevokeAllOthers` returns `error`, matching `contract.SessionWriter` — §7.6).

Round 4 `design-critic` = REWORK; see `023` §9 (round-4). Fixes applied here: **BLOCKER-1** (`writer`
ops open one `tx` and thread it into every `Store`/token write; `store.End(ctx, tx, id, reason)`;
`RevokeAllOthers` uses `Store.EndOtherSessions(ctx, tx, …)` — §7.6), **M4 reopened** (`case *AuthRequest`
→ `case *authRequestRow` (the real type, `models.go:120`) + the `session_id` scan sites named —
`authRequestColumns`/`scanAuthRequest` and `TokenRequestByRefreshToken` — §7.2), **MAJOR-2**
(`SessionWriter` implemented by `internal/opstorage`, not `internal/session` — §7.1/§7.6).

Round 5 `design-critic` = REWORK; see `023` §9 (round-5). Fixes applied here: **MAJOR-1** (the helper's
parameter is `op.TokenRequest`, not `op.IDTokenRequest` — the private-claims hook passes an
`op.TokenRequest` and it is a subset of `op.IDTokenRequest`, so the old signature would not compile;
§7.2), **MAJOR-2** (`/end_session` now contains tokens: §7.3 `endSessionTx` denylists the session's JWT
ATs first (MJ-6 ordering), revokes its refresh + access tokens, then `Store.End` — all in the caller's
tx; the notifier fires after commit; §7.3/§7.6), **MAJOR-3** (not this doc). HTML companions renumbered to
mirror md §7.2/§7.3/§7.6.

Round 6 `design-critic` = **APPROVED WITH CHANGES**; see `023` §9 (round-6). Fixes applied here:
**F1** (§7.3b passed `t` — a `tenancy.Tenant` — to `Notifier.SessionEnded(ctx, tenant, …)` whose param is
`string`: a compile error from the round-5 rewrite; now `t.ID`, md + html), **F3** (§7.3 reworded — the
`023b` eraser **mirrors** the containment shape but does not call `endSessionTx`, since its `family_grant`
denylist is scope-filtered by subject+client, not `session_id`), **F4** (§7.2 — nullable `session_id`
scanned into a non-pointer `string`; both scan sites now `COALESCE(session_id, '')`).

Round 7 `design-critic` = **APPROVED WITH CHANGES**; see `023` §9 (round-7). HTML-companion sync only
(zero md-spec change): **F1** — `023c.html` §7.2 now carries `COALESCE(session_id, '') AS session_id` at
both scan sites (mirroring the md); **F2** — `023c.html` §7.1/§7.4 notifier contract synced to the md
(void `SessionEnded`, `authn.logout.delivered`/`delivery_failed`, `Timeout: 3s`). Also reworded the §7.3
eraser-mirror parenthetical to "denylist-first containment in one tx".

Round 8 `design-critic` = **APPROVED WITH CHANGES**; see `023` §9 (round-8). **B1** — `023c.html` §7.5
reworded: `/revoke` on a refresh token is the md's **grant-scoped** cascade (every access token of the
same `(subject, client_id, session_id)`), not whole-session revocation. **B2** — `offline_access`
open-question framing removed (§3 row, §7.6 bullet, §7.7 item 1; html bullet) → "DECIDED 2026-10-17
(parent §8.1 #2): revoke it". No md-spec/behavior change.

## 13. Approval record
| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-17 | opencode | DRAFT written (research Axis 3 + verified engine `session.go`/`token.go`) | this doc |
| 2026-10-17 | user | Q2 = A (ship back-channel logout in M2.2) | parent §8 |
| 2026-10-17 | user | **Status → `APPROVED`** — sub-design approved with parent `023` (two consecutive clean rounds 9, 10) | parent `023` §10 |
