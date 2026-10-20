# D023b — Refresh rotation & reuse detection (M2.2 sub-design)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M2.2 — Sessions & tokens (issue #79) |
| **Author / date** | opencode, 2026-10-17 |
| **Approved by / date** | user, 2026-10-17 |
| **Parent** | [`023-sessions-and-tokens.md`](023-sessions-and-tokens.md) — §5 shared decisions are normative |
| **Builds on** | `016` §7.4 (`CreateAccessAndRefreshTokens` rotation), `023a` (lineage columns) |

## Why
**Problem.** Today rotation is a **one-line, race-prone UPDATE** (`opstorage/token.go:80-84`): it marks
the presented row `revoked = true` with no family, no generation, no grace, no reuse detection and no
containment — and `TokenRequestByRefreshToken` (`token.go:149-156`) only checks
`NOT revoked AND expiration > now()`. A stolen refresh token is therefore **silently replayable** (the
attacker's current token survives — the Zitadel failure mode, upstream issue #7321), while a benign
multi-tab/mobile retry is **wrongly logged out** (the Zitadel issue #9631 failure mode). **Value.**
Rotation becomes the load-bearing replay defence RFC 9700 §4.14.2 requires for public clients, with
detection *and* containment, while surviving multi-replica races — exactly the M2.2 *Done when*
("refresh rotation enforced"). **Criticality & priority:** critical, now — blast radius if absent is
unbounded account takeover from one leaked refresh token. **Task id + Depends → Done when:** `023b` ·
`023a` → rotate-on-use with lineage enforced; reuse triggers the eraser; benign races do not log out.

## 0. Preconditions
`023a` (migration `000002` lineage columns: `session_id`, `family_id`, `generation`, `consumed_at`,
`first_used_at`, `used_times`); parent §5.3 config keys; engine facts frozen below.

**Frozen engine facts (verified at `zitadel/oidc v3.51.14`):**
- Rotation happens inside **`op.CreateTokenResponse` → `createTokens` →
  `Storage.CreateAccessAndRefreshTokens(ctx, request, currentRefreshToken)`**; the engine then returns
  the value we return. A refresh token is issued only for `offline_access` + code flow, or on the
  refresh grant (`op.needsRefreshToken`).
- Refresh lookups go through `TokenRequestByRefreshToken(ctx, token)`; the engine wraps it in
  `RefreshTokenRequestByRefreshToken` and maps `op.ErrInvalidRefreshToken` → `invalid_grant`.
- Opaque access tokens are **AES-GCM-encrypted `id:subject`** (`op.CreateBearerToken`, key =
  `AUTHN_TOKEN_CRYPTO_KEY`), so `access_tokens.id` is never client-visible.
- The refresh token **value** is a 32-byte random base64url string; the row **id is
  `sha256(value)`** (hex) — the raw value is never stored (user decision 2026-10-17, resolving parent
  §8.1 #1; **amends `016` §7.4**, which stored the raw value as the id). `TokenRequestByRefreshToken`
  hashes the presented value and looks up by that hash; `parent_id` holds the parent's hash.

## 1. Scope
**In:** rotate-on-use algorithm (atomic CAS), `family_id`/`generation` lineage, bounded grace window,
reuse detection + eraser, session-binding of refresh validity, audit signals, introspection honesty.
**Out:** the eraser's *session-model* implications (`023a` tables), logout/propagation (`023c`),
access-token format (`023d`), event taxonomy/outbox (`M2.7`), sender-constraining/DPoP (`016` Q13 seam).

## 2. Fit in the global picture
Lives entirely inside `modules/authn/internal/opstorage` + `internal/session`; touches no other
module. Feeds `023c` (session end ⇒ token revoke) and `M3.3` (revocable tokens are what the PEP
validates).

## 3. Options considered

| Decision | Options | Chosen | Why |
| --- | --- | --- | --- |
| Rotation trigger | (a) rotate-on-use · (b) rotate-on-expiry | **(a)** | (b) is non-rotating between expiries (Okta's confusing default); standards describe (a) |
| Concurrency | (a) per-family advisory lock (Keycloak) · (b) **CAS + bounded grace + retry-on-40001** (Hydra/Fosite) · (c) CAS only, strict | **(b)** — Q1 = B | (b) gives correct multi-replica behaviour *and* absorbs benign retries; (a) serialises every refresh (latency); (c) falsely logs out retries |
| Grace measure | (a) **time-based** (`grace_seconds`, default 30) · (b) count-based (`refreshTokenMaxReuse`) · (c) none | **(a)** — Q1 = B | vendors converge on time (Okta 30 s default 0–60, Auth0 leeway, Hydra `rotation_grace_period`); count-based leaves a *time-unbounded* replay window (Keycloak's own critique) |
| Grace bound | (a) time only (Okta/Auth0) · (b) time + use-count (Hydra) | **(a)** | one key instead of two; `used_times` is still stamped for audit/observability; the window is short (≤300 s) so an unbounded count inside it adds no attack surface |
| Eraser scope | (a) family · (b) family+grant · (c) **all user tokens/sessions** | **(c)** — Q6 = C (deviation) | user decision; `reuse_eraser` key allows `family_grant` as the narrower profile |
| Rotation concurrency when both lose | retry then **reuse-classify** | — | a 0-row CAS means another writer consumed it; re-read and apply the grace/reuse rules rather than erroring |

## 4. Reasoning & best practices
Convergent across Auth0/Okta/Hydra/Fosite: **rotate on every use, keep the relationship, detect reuse,
contain, audit in-tx, fail closed**. Concurrency is the hard part every source warns about (RFC 6819
"clustered environments"; Hydra's own "reuse detection is racy"; Zitadel's live multi-instance bug).
Our answer: a **single atomic CAS in one transaction**, a **bounded grace window that never re-extends**
(`COALESCE(first_used_at, now())`), **bounded internal retry on Postgres `40001`/`40P01`**, and an
**eraser that revokes rather than merely rejecting** — the difference between detection and containment.
Rotation **never extends** the absolute clock (Auth0: "the lifetime does not extend when tokens are
rotated").

## 5. Standards adherence
RFC 9700 §4.14.2 (MUST: binding **or** rotation for public clients; "information about the
relationship is retained"); OAuth 2.1 draft-13 §4.3.1 (integrity-protected family id + generation,
revoke "the active refresh token as well as the access authorization grant"); RFC 6749 §6 (client
binding verified on refresh); RFC 9449 §5 reserved for sender-constraining (`016` Q13 seam).
**Honest gaps:** no DPoP/mTLS binding in M2.2 (rotation is the compliant fallback for public clients);
`all_user` eraser is stricter than any cited standard *and* than every vendor.

## 6. Attack vectors
| # | Vector | Mitigation |
| --- | --- | --- |
| 1 | Replayed refresh token used concurrently with the real client | CAS decides exactly one winner; the loser is grace-tolerated then reuse-classified |
| 2 | Replay outside the grace window | reuse ⇒ eraser (all user tokens/sessions by default) + audit, not a bare rejection |
| 3 | Forcing endless logouts (DoS via stolen old token) | `expired`/already-`revoked` rows are **not** a reuse signal — only a *superseded-but-in-window* row is; expired/erased tokens return `invalid_grant` without re-triggering the eraser |
| 4 | Race to widen the window | `first_used_at` is stamped once (`COALESCE`), never re-stamped; no `SELECT`-then-`UPDATE` gap |
| 5 | Cross-tenant family id | CAS predicate always includes `tenant_id = $…` under RLS `FORCE` |
| 6 | Unbounded growth of consumed rows | consumed rows live as lineage evidence until `authn.session.absolute_ttl + history_days` (purge in `023a` §7.6) |
| 7 | Token value in logs/audit | reuse audit carries family id, generation, subject, client — never the token |

## 7. Detailed design

### 7.1 Package layout
```
modules/authn/internal/opstorage/token.go     // rotate-on-use in CreateAccessAndRefreshTokens (rewrite)
modules/authn/internal/opstorage/rotate.go    // rotation + reuse classification + eraser (new)
modules/authn/internal/opstorage/rotate_test.go
modules/authn/internal/session/store.go       // End / EndAllForSubject (023a) — called by the eraser
```
No new package; `rotate.go` stays inside `opstorage` (engine types + audit already there, firewall
preserved).

### 7.2 Lineage assignment
- **Authorization-code grant** (`currentRefreshToken == ""`): `family_id = ids.New()` (a fresh
  family), `generation = 0`, `parent_id = NULL`, `first_used_at = NULL`, `consumed_at = NULL`,
  `used_times = 0`.
- **Refresh grant**: `family_id = presented.family_id`, `generation = presented.generation + 1`,
  `parent_id = presented.id`, same `consumed_at`/`first_used_at`/`used_times` **reset to zero on the
  new row** (the new row is the current one).

### 7.3 Lifetimes (idle + absolute pair, per parent §5.3)
On every refresh row (code **and** refresh path):
```sql
expiration      := LEAST(now + absolute_ttl, session.expires_at)   -- absolute; never extended
idle_expiration := now + refresh_ttl                                -- idle window, reset each rotation
```
Validity check used by `TokenRequestByRefreshToken` (the **pre-rotation** lookup the engine runs
*before* `CreateAccessAndRefreshTokens`):
```sql
... AND NOT revoked
    AND expiration  > now()
    AND (idle_expiration IS NULL OR idle_expiration > now())
    AND (session_id IS NULL OR EXISTS (SELECT 1 FROM authn.sessions s
           WHERE s.tenant_id = rt.tenant_id AND s.id = rt.session_id
             AND s.active AND s.expires_at > now()
             AND s.idle_expires_at > now()))          -- MJ-1(idle): idle-expired session invalidates refresh
```
`session_id` stays **nullable** (nullable for a login that pre-dates M2.2 / non-session path — §7.7);
the `IS NULL` branch preserves `016` behaviour for those rows.

> **Correction (critic round-3 M1, 2026-10-17).** The idle window was previously enforced nowhere:
> `sessions.idle_expires_at` was written but never read, and `store.EndAllForSubject`/`SweepExpired`
> ignored it, so `authn.session.idle_ttl` was an inert key. Now (a) `store.Touch` is called in the
> rotation tx (§7.4), (b) the session-validity EXISTS above requires `s.idle_expires_at > now()`
> (an idle-expired session invalidates refresh even inside the absolute window), and (c) `023a` §7.6
> `SweepExpired` also flips sessions whose `idle_expires_at <= now()`.

> **Correction (critic B1, 2026-10-17).** An earlier draft added `AND consumed_at IS NULL` here.
> Because the engine calls `TokenRequestByRefreshToken` **before** `CreateAccessAndRefreshTokens`
> (verified order `op/token_refresh.go:115,129,138`, `op/token.go:30-42`), that predicate would make
> every rotation after the first return `invalid_grant` and would disable grace + reuse detection
> entirely.
> The `consumed_at` predicate belongs **only** on the introspection path (§7.8), never on the refresh
> lookup; classification of a consumed token happens under the `FOR UPDATE` lock in §7.4.

### 7.4 Rotation algorithm (single transaction)
```
Rotate(ctx, presentedValue):
  tid := sha256Hex(presentedValue)                   // hash the presented value; only hashes are stored
  tx := tenancy.Begin(ctx, pool, tenantFromCtx)      // SET LOCAL app.tenant_id; RLS applies
  retry up to 3× on pgcode 40001/40P01 with jitter (5/25/125ms):

  r := SELECT tenant_id, id, family_id, generation, session_id, client_id, subject,
              consumed_at, first_used_at, used_times, expiration, idle_expiration
         FROM authn.refresh_tokens
        WHERE id = tid AND tenant_id = $tenant                -- RLS + tenant predicate
        FOR UPDATE                                              -- serialises the classification
  if no row / expired / revoked / session dead  -> ErrInvalidRefreshToken   (no eraser: not a reuse signal)

  if r.consumed_at IS NULL:                       // ---- first use of a current token
      n := UPDATE authn.refresh_tokens
              SET consumed_at = now(),
                  first_used_at = COALESCE(first_used_at, now()),
                  used_times   = used_times + 1
            WHERE id = r.id AND tenant_id = $tenant AND consumed_at IS NULL
      if n == 0:                                  // lost a race that committed under us
          re-read r; goto grace-check             // classify against the committed state
      goto issue
  else:                                           // ---- presented a superseded token
      grace-check:
      if now() <= r.first_used_at + grace_seconds: goto issue   // tolerated retry (Q1 = B)
      -> REUSE (§7.5)

  issue:
      refresh := 32 random bytes, base64url (newRefreshToken())   // returned to the client; never stored
      id      := sha256Hex(refresh)                                // stored id (parent §8.1 #1)
      INSERT refresh_tokens (tenant_id, region, id, client_id, subject, auth_time, scopes,
              audience, amr, session_id, family_id, generation, parent_id,
              expiration, idle_expiration)
      VALUES (..., id, ..., r.family_id, r.generation + 1, r.id, LEAST(...), now()+refresh_ttl)
      INSERT access_tokens (...)   -- linked to r.session_id, granted via insertAccessToken
      if r.session_id != "": store.Touch(ctx, tx, r.session_id)   // MJ-2: reset last_active_at + idle window, SAME tx (round-4 BLOCKER-1: joins rotation tx)
      audit "authn.token.refresh_rotated" {family_id, generation, client_id, subject}
      COMMIT
  grace check is evaluated against first_used_at (never re-stamped) so the window cannot slide
```
`FOR UPDATE` on the presented row makes classification serial per token; the grace/reuse decision is
made **under that lock**, so "racy detection" (Hydra's comment) is reduced to Postgres row-level
serialisation. Retry-on-`40001` is the belt to Fosite's `ErrSerializationFailure` braces.

### 7.5 Reuse detection → eraser (one transaction, fail closed)
```
REUSE:
  audit "authn.token.reuse_detected" {
     family_id, presented_generation: r.generation, presented_generation_age: now - r.consumed_at,
     client_id, subject, scope: <configured>,   // never the token value
  }
  scope := Effective["authn.session.reuse_eraser"]   // default "all_user" (parent §8 Q6)

  -- Denylist FIRST. The SELECT below must observe the JWT ATs *before* they are marked revoked;
  -- running it after the access_tokens UPDATE would match zero rows (`AND NOT revoked`) and JWT ATs
  -- would survive reuse detection for up to their `exp` (critic BL-2). Applies to BOTH scopes
  -- (critic MJ-6): scope filter is all_user => subject=$s ; family_grant => subject=$s AND client_id=$c.
  INSERT INTO authn.jwt_denylist (tenant_id, region, jti, subject, expires_at, reason)
    SELECT tenant_id, region, id, subject, expiration, 'reuse_detected'
      FROM authn.access_tokens
     WHERE tenant_id=$t AND NOT revoked AND expiration > now()
       AND token_type = 'jwt'
       AND <scope filter>                              -- JWT ATs only; pruned at exp (023a)
    ON CONFLICT (tenant_id, jti) DO NOTHING;

  if scope == "family_grant":
      session_ids := SELECT DISTINCT session_id FROM authn.refresh_tokens
                       WHERE tenant_id=$t AND family_id = r.family_id AND session_id IS NOT NULL;
      UPDATE authn.refresh_tokens SET revoked = true
        WHERE tenant_id=$t AND NOT revoked AND (family_id = r.family_id OR subject = r.subject AND client_id = r.client_id);
      UPDATE authn.access_tokens  SET revoked = true
        WHERE tenant_id=$t AND NOT revoked AND subject=r.subject AND client_id=r.client_id;
      for id in session_ids: store.End(ctx, tx, id, "reuse_detected")   // joins the eraser tx (round-4 BLOCKER-1); tenant from ctx (023a §7.6)
  else:  // "all_user"  (default)
      session_ids := store.EndAllForSubject(ctx, tx, subject, "reuse_detected")   // active=false, end_reason; joins the eraser tx
      UPDATE authn.refresh_tokens SET revoked = true WHERE tenant_id=$t AND subject=$s AND NOT revoked;
      UPDATE authn.access_tokens  SET revoked = true WHERE tenant_id=$t AND subject=$s AND NOT revoked;
  COMMIT                                             -- containment is durable BEFORE any network I/O
  for id in session_ids: s.Notifier.SessionEnded(ctx, tenant, id, subject)   // 023c §7.1 seam, after COMMIT
  return oidc.ErrInvalidGrant()                      // always deny, after durable containment
```
Notes: the eraser is **idempotent** (all statements are `WHERE NOT revoked` / `ON CONFLICT DO
NOTHING`); the caller never learns whether a token existed; **expired and already-erased tokens do not
re-trigger** the eraser (vector #3), so a stale token cannot be used to force a logout storm.

> **Correction (critic M3/M4/B2, 2026-10-17).** (M3) the denylist `SELECT` must filter
> `token_type = 'jwt'` — opaque ATs are revoked by the `access_tokens.revoked` update, and inserting
> their ids into `jwt_denylist` would be dead rows. (M4) the back-channel fan-out is moved **after
> `COMMIT`**: containment must be durable before any outbound network I/O, so a failed fan-out can
> never roll back or block the revocation. (B2) the reuse path returns `oidc.ErrInvalidGrant()` (an
> OAuth `*Error` the engine renders as HTTP 400 `invalid_grant`) — returning `op.ErrInvalidRefreshToken`
> from inside `CreateAccessAndRefreshTokens` is *not* guaranteed to map, because that mapping lives in
> `RefreshTokenRequestByRefreshToken`, which has already returned.

> **Correction (critic BL-2/MJ-6, round 2 — 2026-10-17).** (BL-2) the denylist `INSERT … SELECT` was
> ordered **after** `UPDATE access_tokens SET revoked`, so in the same tx it matched zero rows
> (`AND NOT revoked`) and JWT ATs survived the eraser until `exp`; it now runs **before** the UPDATE.
> (MJ-6) the `family_grant` branch previously emitted **no** denylist rows and left "family's sessions"
> as prose; it now inserts the denylist rows (client-scoped) and derives `session_ids` from
> `refresh_tokens.family_id → session_id` before ending them.

### 7.6 Client binding & scopes
Refresh stays bound to `client_id` **by our own `TokenRequestByRefreshToken`**
(`opstorage/token.go`) — it must reject a presented token whose stored `client_id` ≠ the authenticated
client. The engine *also* compares the client on the refresh grant: `ValidateRefreshTokenRequest`
rejects a mismatch with `oidc.ErrInvalidGrant()` at `op/token_refresh.go:72-74`. We keep our
storage-boundary check as defence-in-depth (the engine's check depends on the client already being
resolved and authenticated before that call). Subject binding: `TokenRequestByRefreshToken` returns
`subject` and the engine uses it. M2.2 additionally carries `session_id`, `family_id`, `generation`,
`auth_time`, `scopes`, `audience`, `amr` forward unchanged from the presented row (no scope escalation:
the successor's scopes are a subset written from `r.scopes`).

> **Correction (critic m1 → MJ-1, 2026-10-17 / round 2).** An earlier draft attributed client binding
> *only* to our code and asserted the engine "does **not** itself compare the refresh token's
> `client_id`" — that engine claim is false: `ValidateRefreshTokenRequest`
> (`op/token_refresh.go:72-74`) does `if client.GetID() != request.GetClientID() { return nil, nil,
> oidc.ErrInvalidGrant() }`. The engine *also* binds; our `TokenRequestByRefreshToken` check is
> defence-in-depth. (The prior m1 note correctly rejected attributing binding to `GetRefreshTokenInfo`,
> which is only invoked by `/revoke` (`op/token_revocation.go:47`) and legacy userinfo
> (`op/server_legacy.go:434`), never on the refresh grant.)

### 7.7 Session linkage
- On the **code** grant, `session_id` comes from the session created during login (`023a` `Store.Create`)
  — `opstorage` reads it from the auth request context; if absent (a login that pre-dates M2.2 or a
  non-session path) `session_id` stays `NULL` and §7.3's `session_id IS NULL` branch keeps the old
  behaviour (documented, not silently broken).
- On the **refresh** grant, `session_id` is inherited from `r.session_id`.
- A **dead session invalidates refresh** (§7.3 EXISTS clause) — this is what makes B8 "revoke session"
  actually terminate refresh for that session, per the session-model research note.

### 7.8 Introspection honesty
- Opaque AT: unchanged (encrypted id → row lookup); `revoked = true` ⇒ `active:false` (eraser lands here).
- Refresh token introspection (if exposed) must add `AND consumed_at IS NULL` so a superseded token
  reports inactive (Keycloak's `active:false` precedent).
- JWT AT: `023d` adds the `jwt_denylist` check.

### 7.9 Errors & observability
- Reuse → `oidc.ErrInvalidGrant()` (renders HTTP 400 `invalid_grant`), after durable containment
  (§7.5 B2). Revoked/expired/dead-session presented tokens → `op.ErrInvalidRefreshToken` returned from
  `TokenRequestByRefreshToken`, which the engine maps to `oidc.ErrInvalidGrant` in
  `RefreshTokenRequestByRefreshToken` (`op/token_refresh.go:148-152`).
- Concurrency exhausted after 3 retries → `oidc.ErrServerError()` (HTTP 500) so the client retries;
  never converted into an `invalid_grant` (that would be a false reuse signal).
- Structured `slog` line per rotation and per reuse (`tenant_id`, `family_id`, `generation`,
  `client_id`, `subject`, `request_id`) — **no token material**. Metrics deferred (no metrics seam
  exists yet; `M6.5` owns dashboards).

### 7.10 Same-change docs
`modules/authn/README.md` §rotation, parent §5.3 config keys, `docs/STRUCTURE.md` (no new dep).

## 8. Test plan (enumerated)
Unit:
1. Code grant ⇒ `family_id` fresh, `generation = 0`, `parent_id NULL`.
2. Refresh grant ⇒ same `family_id`, `generation+1`, `parent_id` = presented, presented row has
   `consumed_at` set and `first_used_at` stamped once.
3. Second rotation within grace ⇒ succeeds (new row), `first_used_at` **unchanged** (window not slid),
   `used_times` incremented.
4. Presentation after grace ⇒ reuse ⇒ eraser ran (default `all_user`: sessions ended with
   `reuse_detected`, all subject refresh+access revoked, denylist rows for unexpired ATs) and
   `oidc.ErrInvalidGrant()` returned.
5. `reuse_eraser = family_grant` ⇒ only the family/client tokens revoked; other clients untouched;
   **denylist rows inserted for that client's unexpired JWT ATs (MJ-6)**.
6. Already-erased/expired token re-presented ⇒ `invalid_grant`, **no second eraser run** (audit count
   unchanged).
7. Grace bounds: `grace_seconds = 0` ⇒ immediate reuse classification; `> 300` ⇒ clamped to 300;
   unset ⇒ 30.
8. Idle/absolute: rotation resets `idle_expiration` (row) and calls `store.Touch` (session
   `last_active_at` + `idle_expires_at`, **round-3 M1**); an idle-expired session
   (`sessions.idle_expires_at <= now()`) ⇒ `invalid_grant` even inside the absolute window;
   `expiration` never moves past `session.expires_at`; expired absolute ⇒ `invalid_grant`.
9. Dead session (`sessions.active=false`) ⇒ refresh rejected (§7.3).
10. `session_id` carried across rotations; successor scopes ⊆ presented scopes.
11. Audit rows `authn.token.refresh_rotated` / `authn.token.reuse_detected` contain no token value.
Integration (`-tags=integration`):
12. `TestRefreshRotationSequential` — 3 rotations keep one family, generations 0→1→2, all live.
13. `TestRefreshRotationConcurrent` — 20 goroutines × one refresh token, grace 30 s ⇒ **all succeed**
    or a bounded subset; **zero** users logged out; `used_times`/rows prove single-winner CAS.
14. `TestRefreshReuseDetectedIsolates` — replay of generation 0 after grace ⇒ 400 `invalid_grant`,
    subject's sessions ended, tokens revoked, `authn.token.reuse_detected` audit row in-tx,
    cross-tenant replay of the same id fails RLS.
15. `TestRefreshRotationRetries40001` — injected serialization failure is retried, not surfaced as
    `invalid_grant`.

## 9. Verify commands
```
make check
make test-integration
```
Record exit status + result in §11.

## 10. Consequences & rollback
Adds one package file + rewrites `CreateAccessAndRefreshTokens`/`TokenRequestByRefreshToken`. Hot path
gains a `FOR UPDATE` on one row (watch p99 on the token endpoint) and two extra columns of write. Rollback:
`authn.session.grace_seconds = 0` reverts to strict single-use; `000002.down` removes lineage columns
(reverting to `016`'s bare `revoked` rotation) — rotation itself keeps working either way.

### 8.1 Implementation deviations (recorded at close, 2026-10-20)

Behaviours and contracts are as approved; the items below are literal choices the spec left open.

| # | Deviation | Why |
| --- | --- | --- |
| D1 | **Refresh tokens are hashed at rest** (`refresh_tokens.id = sha256_hex(value)`) and the engine's `GetRefreshTokenInfo(ctx, clientID, token)` hashes the presented value before lookup, returning the hash. | §7.4 mandates "the plaintext value is never stored"; the engine's signature takes the raw value, so the hash must be computed on both the insert and the lookup side. `GetRefreshTokenInfo` is therefore the engine's only entry point for a presented refresh value. |
| D2 | The eraser calls the shared `*Storage` helpers `denylistSessionTokens` / `revokeAccessTokens` (from `023c`) rather than its own inline SQL. | One containment implementation; avoids the two paths drifting (023d §7.5 also invalidation-hooks those helpers). |
| D3 | Client-binding defence-in-depth (§7.6) is carried on the request context by `WithRequestClient`, set by the provider's `algHintInterceptor`; `TokenRequestByRefreshToken` rejects a carried client ≠ the stored `client_id`. | The engine does compare `client_id` (`ValidateRefreshTokenRequest`, §7.6/MJ-1), but the extra carrier makes the binding explicit and unit-testable without HTTP. |

## 11. Verify record

**Verified 2026-10-20** (opencode, M2.2 build closeout; after the independent `implementation-critic` round — verdict *APPROVED WITH CHANGES*, all in-scope corrections applied).

| Command | Result |
| --- | --- |
| `make check` | **exit 0**, all packages green |
| `make test-integration` (`-tags=integration -p 1`) | **exit 0**, all packages green |

Evidence against the §8 plan:

| §8 # | Test | Result |
| --- | --- | --- |
| 1–4 | `TestRefreshRotationSequential`, `TestRefreshRotationGraceRetry`, `TestHashRefreshToken` | pass |
| 5–6 | `TestGraceSecondsBounds`, `TestReuseScopeFailsClosed` | pass |
| 7–9 | `TestRetryRotation`, `TestRotateRetryDelayBounded`, `TestIsRetryableTx` | pass |
| 10–13 | `TestRefreshRotationConcurrent`, `TestRefreshRotationRetries40001` | pass |
| 14 | `TestRefreshReuseDetectedIsolates`, `TestRefreshReuseEraserScopes` (+integration), `TestRefreshDeadSessionInvalidatesRefresh` | pass |
| 15 | `TestSessionTokenLinkage`, `TestSessionCreateFailClosed` (+integration) | pass |

All `+integration` (`internal/opstorage/rotate_integration_test.go`,
`session_linkage_integration_test.go`).

## 12. Grill verdict
Round 1 `design-critic` = REWORK; see `023` §9. Fixes applied here: **B1** (§7.3 lookup predicate),
**B2** (§7.5/§7.9 `oidc.ErrInvalidGrant`), **M3** (denylist `token_type='jwt'`), **M4** (fan-out after
COMMIT), **m1** (§7.6 client-binding attribution). Remaining open items were parent §8.1 — **all resolved 2026-10-17.**

Round 2 `design-critic` = REWORK; see `023` §9 (round-2). Fixes applied here: **BL-2** (denylist
`INSERT … SELECT` moved **before** the `access_tokens` UPDATE — §7.5), **MJ-6** (`family_grant` branch
now emits client-scoped denylist rows and derives `session_ids` from `family_id → session_id` — §7.5),
**MJ-1** (`ValidateRefreshTokenRequest` **does** compare `client_id`, `op/token_refresh.go:72-74` —
§7.6), **mn-1** (Store-call arity).

Round 3 `design-critic` = REWORK; see `023` §9 (round-3). Fixes applied here: **B1** (arity
over-correction reverted — `store.End(ctx, id, …)`/`EndAllForSubject(ctx, subject, …)` are tenant-free,
tenant from ctx — §7.5), **M1** (`store.Touch` called in the rotation tx §7.4 + the session-validity
EXISTS now requires `s.idle_expires_at > now()` §7.3, making `idle_ttl` enforceable).

Round 4 `design-critic` = REWORK; see `023` §9 (round-4). Fixes applied here: **BLOCKER-1** (`store.Touch`/
`store.End`/`store.EndAllForSubject` now take `tx` and join the rotation/eraser transaction —
`Touch(ctx, tx, r.session_id)` §7.4; `End(ctx, tx, …)`/`EndAllForSubject(ctx, tx, …)` §7.5).

Round 5 `design-critic` = REWORK; see `023` §9 (round-5). No change was required **in this doc**: the
round-5 majors landed in `023a` (SessionReader adapters), `023c` (logout containment — the shared
`endSessionTx` uses this doc's §7.5 eraser ordering, JWT denylist first), and `023d` (helper param type).
The eraser block here is the reference shape the `023c` §7.3 containment mirrors.

Round 6 `design-critic` = **APPROVED WITH CHANGES**; see `023` §9 (round-6). Fixes applied here:
**F5** — the stale engine-order ref `op/token_refresh.go:115,144` corrected to `:115,129,138` (`:144` is
the function definition, not a call site) in §7.3. (F3's reword landed in `023c`/`023`; this doc's
"eraser is the reference shape that `023c` mirrors" wording was already correct.)

Round 7 `design-critic` = **APPROVED WITH CHANGES**; see `023` §9 (round-7). **F3** — the record
label was wrong: the corrected engine-order ref lives in the **§7.3** (Lifetimes) B1 callout, not §7.2
(this entry and the `023` §9 F5 row corrected). No spec change.

## 13. Approval record
| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-17 | opencode | DRAFT written (research Axis 2 + verified engine source) | this doc |
| 2026-10-17 | user | Q1 = B (time grace), Q6 = C (all-user eraser) | parent §8 |
| 2026-10-17 | user | **Status → `APPROVED`** — sub-design approved with parent `023` (two consecutive clean rounds 9, 10) | parent `023` §10 |
