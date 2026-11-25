# 032a — Cross-module identity seams for auth flows (M2.4/M2.5 slice S1a)

> **Part:** 3 — AuthN engines (M2)
> **Task:** M2.5 `[~]` (reopen slice S1a; serves M2.4 indirectly)
> **Depends:** M1.2 `[x]`, M1.3 `[x]`, M1.4 `[x]` (all done)
> **Status:** `APPROVED` (2026-10-22 — user approval in chat; grill rounds §9/§10 + §10.1 addendum recorded)
> **Owner module:** `modules/directory` (seam + implementation); consumed later by `modules/authn` (S2)
> **Parent:** [`032-authn-flows-rework.md`](032-authn-flows-rework.md) — shared decisions D-S1…D-S6
> **Related:** `031` §11.6 (subject resolver precedent), `spec.md` §5.1, `021a` (A1/A2), research axis 1
> **Research:** `docs/research/2026-10-22-technical-authn-credential-mfa-seams.md` §1 (F1.1–F1.3, R1.1–R1.4)
> **HTML companion:** `032a-identity-seams.html`

## 0. Why we're building this (preamble — required)

**Problem statement.** Authn cannot check a password. Its flow handler authorizes a fixed seed
subject (`modules/authn/internal/flows/handler.go:131`), and the two things a real login needs —
"map this identifier to a user" and "does this password match?" — live in the directory's `internal/`
packages (`internal/identifiers/store.go:165` `Lookup`, `internal/credentials/store.go:95` `Verify`),
which no other module may import (STRUCTURE rule 2; `scripts/check-boundaries.sh:77-78` blesses only
`/contract` imports). The `internal/mfa` package cannot fill the gap either: it is unimported and its
policy decoder is a stub. Without a seam, S2 (sign-in) has nothing to call and would be forced to
either break the boundary or keep authorizing an impostor.

**Value.** This slice delivers the security-critical core of login as a directory-owned capability:
a password check whose every failure is one uniform outcome with equalized timing (no user-enumeration
oracle), and an identifier→subject lookup that authn can reach across the boundary. It is the
foundation the whole `032` rework (S2 sign-in → S3 MFA → S4 registration) stands on, and the piece
Part 3's proof gate ("OIDC login round-trip with passkey + MFA") cannot demo without.

**Criticality & priority.** Highest-criticality slice of the rework: it defines the authN trust
boundary's contract shape; getting the error taxonomy or timing wrong ships an enumeration
vulnerability into every tenant. Priority: **first** in the `032` slice order (parallel-safe with
S1b `libs/ui`, blocking S2). Task id **M2.5** (*Depends* UX.6, 1.3, 2.2 → *Done when* "flows collect
profile attributes per schema; validation rejections are server-side and safe") — this slice is the
"server-side authority" half of that sentence's credential check.

## 1. Scope

**In scope**
1. Two new consumer-facing interfaces in `modules/directory/contract`: `CredentialVerifier`,
   `IdentifierResolver` (+ the shared uniform-error sentinel).
2. One directory-internal implementation package `internal/loginverify` (lookup + status check +
   argon2 verify + equalization), implementing both interfaces.
3. Root-package constructors (`directory.NewCredentialVerifier`, `directory.NewIdentifierResolver`)
   following the `NewSubjectResolver` precedent (`modules/directory/subject.go`).
4. Directory integration + unit tests (enumerated in §6).
5. **Username `@` write-guard** (§8 Q3, user decision 2026-10-22): sentinel
   `identifiers.ErrUsernameAtSign`, rejected in `Store.EnsureTx` after normalization (the single
   insert path — admin user-create, B4, and S4 registration all funnel through it); one
   `mapIdentifierErr` case → 422. **Writes only** — `NormalizeUsername` stays permissive so
   pre-existing rows remain resolvable at login and by 031's subject resolver.
6. **No-credential timing equalization** (§8 Q4, user decision 2026-10-22, option A): sentinel
   `credentials.ErrNoCredential` returned by `credentials.Store.Verify` on the missing-row branch,
   so `loginverify` can run one decoy verify there — the branch previously cost **zero** argon2
   while a miss cost one (partial enumeration oracle, implementation-critic BLOCKER #1). The
   sentinel is equalized away and never surfaces; every other `Verify` error stays infrastructure.

**Out of scope** (named owners, nothing dropped)
- Wiring into `authn.Deps`/`flows.Deps` and flipping `loginSubmit` — **S2** (`032c`). This slice adds
  **no dead Deps fields** (rule 10); the seam ships with its own tests as the proof.
- Rate limiting / lockout policy keys — S2 open question (research §5 Q1).
- `AttributeSchemaReader` / `UserWriter` seams — **S4** (`032e`), when registration consumes them.
- Verified-identifier enforcement at login — open question §8 Q1.

**Contract impact**: events: **none** · openapi: **none** (in-process seam only) · db: **none** (reads
existing `directory.identifiers` / `directory.credentials` / `directory.users`; no migration, no DDL).

## 2. Constraints (inherited — not re-litigated)

- **D-S1/D-S2** (parent `032` §3): directory owns credentials + identifiers; uniform credential
  outcome; equalization inside the directory.
- STRUCTURE rule 2: one owner per store; cross-module = `/contract` only.
- STRUCTURE rule 4: tenant context only from the verified session/token/request path — here, the
  tenant id is supplied by the caller (authn's issuer middleware resolved it from the path slug via
  `directory.NewResolver`, `modules/authn/internal/mount/mount.go:61-67`), never from raw body input
  the directory trusts on its own; every query runs under `tenancy.Begin` → `SET LOCAL app.tenant_id`
  with RLS (`libs/tenancy/tenancy.go:34-49`).
- **No existence oracle** (research F1.2): unknown identifier and wrong password are the *same*
  error value returned after the *same* class of work.
- Existing behaviours preserved: `credentials.Store.Verify` is reused, not reimplemented — its
  missing-credential branch now signals `credentials.ErrNoCredential` instead of `(false, nil)` so
  the login seam can timing-equalize it (§8 Q4; the sentinel is equalized away and never surfaces),
  and the identifiers PRECIS normalization (`internal/identifiers/normalize.go:67+`) is reused as-is.

## 3. Options considered

**O1 — Seam shape (the central decision).**

- **A (chosen): one method that resolves AND verifies** —
  `CredentialVerifier.VerifyPassword(ctx, tenantID, identifier, password) (subject, error)`.
  Rationale: kratos's two-step (resolve, then compare, `.refs/kratos/selfservice/strategy/password/login.go:120-131`)
  works only because both steps live in one package; splitting them across a module boundary forces
  *every* caller to sequence them correctly, and each mis-sequenced caller reopens the enumeration
  and timing oracles. It also mirrors zitadel's single command
  `HumanCheckPassword` (`.refs/zitadel/internal/command/user_human_password.go:359-384`), which loads
  policy, checks existence and compares in one call with a tarpit hook. Cost of the rejected
  two-interface split: N callers × oracle-mitigation code.
- **B: two interfaces (`IdentifierResolver.Lookup` + `CredentialVerifier.Verify(subject, password)`).**
  Reads symmetric with `contract.UserResolver`, but pushes normalization, branch-ordering and
  equalization into authn (consumer) — rejected for F1.2 (research R1.1 rejects it explicitly).
- **C: authn calls the directory's admin HTTP API over loopback.** Rejected: an in-process contract
  seam is what the architecture requires (boundary test blesses `/contract` only); a loopback HTTP
  hop adds latency and a second auth surface to the hottest authN path.

**O2 — Equalization mechanism.**

- **A (chosen): dummy argon2 verify against a lazily generated decoy PHC hash on the
  unknown-identifier path.** The decoy is generated once (`sync.Once`) with the *current* default
  hasher (`spi.DefaultHasher`), so the work on a miss equals the work on a real compare under any
  operator KDF override (D011 §3.3). This subsumes kratos's separate `RandomDelay`
  (`.refs/kratos/x/time.go:35-42`): the argon2 cost *is* the delay, so no tunable sleep constant
  exists to get wrong.
- **B: fixed/`RandomDelay` sleep.** Costlier to tune, weaker (sleep ≠ argon2 CPU+memory profile),
  rejected.
- **C: equalization in authn.** Rejected — authn would have to know which branch happened to decide
  whether to delay; that knowledge *is* the oracle (research R1.2).

**O3 — `IdentifierResolver` method set.**

- **A (chosen): `ResolveSubject(ctx, tenantID, identifier) (subject, error)` — subject only.**
  The A1 method list (password / passkey / federated) is **tenant-config driven** (rendered from
  `tenantconfig.Effective` in S2), not per-user — a per-user method answer is an existence oracle
  with no offsetting UX gain (research open question 5 leaned this way). The real consumer of
  identifier→subject is the WebAuthn **allow-list** path (S2) and post-first-factor contexts (MFA
  target, "not you?" re-entry).
- **B: `Route(...) (methods []string, err)`** as sketched in research R1.1. Rejected: it bakes a
  per-user pre-auth disclosure into the contract; the tenant already knows which methods it enables.

## 4. Shared decisions (normative for this slice)

- **S-a1 — One uniform sentinel.** `contract.ErrInvalidCredentials` (a package-level
  `errors.New`) is returned for *every* authentication failure: empty identifier, empty password,
  identifier not found, user `disabled`/`deleted`, no `password` credential row, password mismatch.
  Callers must branch only on `errors.Is(err, contract.ErrInvalidCredentials)` → uniform user
  response; any other error is infrastructure → 500, deny-closed (never "verified").
- **S-a2 — `ResolveSubject` returns `contract.ErrUserNotFound`** (already declared,
  `modules/directory/contract/resolver.go:9`) for unknown/non-active subjects, and equalizes on
  **BOTH branches**: the found path also runs one decoy verify before returning the subject, so
  found and not-found cost one argon2 each (an equalize-on-miss-only design would make *not-found*
  ~100 ms *slower* than found — a timing oracle on the pre-auth surface; round-2 finding 2).
  **Consumer posture (§8 Q2, answered by user: Option A):** the S2 passkey challenge never withholds
  the challenge on a miss — it renders the dummy-credential branch (the 026c anti-oracle pattern,
  `internal/webauthn/flows.go:267-271`), so response shape + error value + timing are all uniform
  and no existence signal remains; a dummy-assertion failure maps to the uniform credential error.
  The only residual under Option A is allow-list *length* (k real credentials vs. one dummy),
  accepted as negligible (§8 Q2).
- **S-a3 — Identifier candidates are classified deterministically from the raw string**, tried in a
  fixed order, first hit wins (see §5.3). No per-tenant configuration in this slice.
- **S-a4 — `verified` is NOT enforced at login** in this slice (§8 Q1 **answered by the user:
  enforcement is tenant-configurable, default = allow non-verified users** — so this slice ships
  the default posture only; the seam never reads `verified`, and the config key + gate arrive with
  `032e` alongside the verification flow that sets the flag): registration
  (S4) does not yet produce verified identifiers, so enforcing it now would lock out every
  self-registered user.
- **S-a5 — Users with `status <> 'active'` fail uniformly** (disabled and deleted are
  indistinguishable from wrong-password to the caller; both get the decoy verify).
- **S-a6 — PII boundary**: error values carry no identifier, no subject, no password (feeds M2.7).
  This slice adds **no logging call sites** (the implementation is logging-free; authN-path log
  discipline is S2's concern when the caller exists). Equalization degradation is made observable
  by *test* instead of log: the decoy generator retries until it succeeds (never consumes its
  once-per-process attempt on failure), and I9/I17 assert the counter moves — a wiring-order bug
  fails CI rather than silently disabling the defense in production.

## 5. Implementation walkthrough

### 5.1 Files created/modified

| File | Action |
| --- | --- |
| `modules/directory/contract/credentials.go` | **create** — `CredentialVerifier` + `ErrInvalidCredentials` |
| `modules/directory/contract/identifiers.go` | **create** — `IdentifierResolver` |
| `modules/directory/internal/loginverify/verify.go` | **create** — implementation |
| `modules/directory/internal/loginverify/verify_test.go` | **create** — unit tests (classification table) |
| `modules/directory/internal/loginverify/verify_integration_test.go` | **create** — integration tests (`//go:build integration`) |
| `modules/directory/login.go` | **create** — root constructors (mirrors `subject.go`) |
| `modules/directory/internal/identifiers/errors.go` | **modify** — add `ErrUsernameAtSign` (§8 Q3 work item 5) |
| `modules/directory/internal/identifiers/store.go` | **modify** — `EnsureTx` rejects `@`-usernames after normalize (write-only guard) |
| `modules/directory/internal/httpapi/support.go` | **modify** — `mapIdentifierErr` case → 422 with the explanatory message |
| `modules/directory/internal/httpapi/httpapi_test.go` | **modify** — `mapIdentifierErr` 422 unit case (§6 I19) |
| `modules/directory/internal/credentials/errors.go` | **modify** — add `ErrNoCredential` (§8 Q4 option A) |
| `modules/directory/internal/credentials/store.go` | **modify** — `Verify` returns `ErrNoCredential` on the missing-row branch |
| `modules/directory/internal/credentials/credentials_integration_test.go` | **modify** — the two missing-row assertions (`Remove`, `isolation`) now expect `ErrNoCredential` |
| `modules/directory/README.md` | **modify** — add the two seams to the contract surface table |
| `docs/STRUCTURE.md` | **no change** (no new lib, no new dep) |

No migration. The `internal/credentials` change (§8 Q4, post-build BLOCKER fix) is one sentinel
+ one return value: `Verify`'s only production caller is `loginverify`, so nothing else moves;
the authn module is untouched. Pre-existing directory files otherwise touched are
the three guard files above (§8 Q3 work item 5): a sentinel in `internal/identifiers/errors.go`,
a write-only check in `EnsureTx`, and one `mapIdentifierErr` case in `internal/httpapi` —
`NormalizeUsername` itself is deliberately untouched so pre-existing rows stay resolvable.

### 5.2 Exact signatures

```go
// modules/directory/contract/credentials.go
package contract

import (
	"context"
	"errors"
)

// ErrInvalidCredentials is the single, uniform failure of a password check.
// Every authentication failure the directory can produce — unknown identifier,
// disabled or deleted user, no password credential, mismatched password, empty
// input — returns this same error value after the same class of work, so a
// caller cannot distinguish the branches (no user-enumeration oracle; 032a S-a1,
// research F1.2). Callers must map it to one user-facing outcome; every other
// error is an infrastructure failure and must be treated deny-closed.
var ErrInvalidCredentials = errors.New("directory: invalid credentials")

// CredentialVerifier is the directory-owned password check that authn's login
// flows consume across the module boundary (M2.5 S2). The directory owns
// credentials (user decision 2026-10-22), so verification lives here — not in
// the caller — and the caller never sees which branch failed.
type CredentialVerifier interface {
	// VerifyPassword resolves identifier (raw user input: username, email or
	// phone — classified and PRECIS-normalized internally) to the tenant's
	// ACTIVE user and compares password to the stored PHC hash. It returns the
	// subject (the directory user's opaque id) on success.
	//
	// Failures: ErrInvalidCredentials for every authentication failure (S-a1);
	// any other error is infrastructure (deny-closed — never "verified").
	// No identifier, subject or password appears in any returned error.
	VerifyPassword(ctx context.Context, tenantID, identifier, password string) (subject string, err error)
}
```

```go
// modules/directory/contract/identifiers.go
package contract

import "context"

// IdentifierResolver resolves a login identifier to its owning directory
// subject across the module boundary (M2.5 S2: the WebAuthn allow-list path and
// post-first-factor contexts). It is deliberately subject-only: which credential
// methods a tenant offers is tenant configuration (tenantconfig.Effective), never
// a per-user answer (032a O3-A, research open question 5).
type IdentifierResolver interface {
	// ResolveSubject returns the subject of the tenant's ACTIVE user whose
	// login identifier equals value (any type; classified and normalized
	// internally). It returns ErrUserNotFound when no active user matches, with
	// timing equalized against the found case (032a S-a2).
	ResolveSubject(ctx context.Context, tenantID, identifier string) (subject string, err error)
}
```

```go
// modules/directory/login.go  (package directory — root wiring, mirrors subject.go)
package directory

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/loginverify"
)

// NewCredentialVerifier returns the directory-owned password check (032a). The
// composition root injects it into authn's flows (S2) without importing
// directory internals.
func NewCredentialVerifier(pool *pgxpool.Pool) contract.CredentialVerifier {
	return loginverify.New(pool)
}

// NewIdentifierResolver returns the directory-owned identifier→subject lookup
// (032a), same wiring pattern as NewSubjectResolver.
func NewIdentifierResolver(pool *pgxpool.Pool) contract.IdentifierResolver {
	return loginverify.New(pool)
}
```

```go
// modules/directory/internal/loginverify/verify.go
package loginverify

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/spi"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/credentials"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/identifiers"
)

// Verifier implements contract.CredentialVerifier and contract.IdentifierResolver
// over the directory's own stores (032a). One concrete type, two interfaces:
// both paths share identifier classification, the ACTIVE-status gate and the
// decoy-verify equalization.
type Verifier struct {
	ids   *identifiers.Store
	creds *credentials.Store
	pool  *pgxpool.Pool

	decoyMu     sync.Mutex
	decoy       string // PHC hash used for the equalization dummy verify ("" = not generated yet)
	decoyHasher spi.PasswordHasher // hasher the decoy was generated with (drift detection)

	dummyRuns atomic.Int64 // test-visible count of equalization verifies (I9/I10/I14/I17)
}

func New(pool *pgxpool.Pool) *Verifier {
	return &Verifier{ids: identifiers.New(pool), creds: credentials.New(pool), pool: pool}
}

// decoyHash returns the decoy PHC hash, generating (or RE-generating) it when
// needed. Two properties matter (round-2 findings 3–4):
//   - it is the only caller that populates v.decoy, and equalize() calls it —
//     the decoy can never be a permanently dead field;
//   - a failed generation is NOT cached: the next call retries, so a transient
//     wiring-order bug (hasher registered after first use) self-heals instead of
//     disabling equalization for the process lifetime;
//   - the decoy is regenerated whenever the current default hasher differs from
//     the one it was generated with, so an operator KDF default switch
//     (spi.SetDefaultHasher) is matched on the next miss — no stale constant.
func (v *Verifier) decoyHash() string {
	h, err := spi.DefaultHasher()
	if err != nil {
		return "" // no hasher registered: equalize degrades to a no-op (verified by I17)
	}
	v.decoyMu.Lock()
	defer v.decoyMu.Unlock()
	if v.decoy != "" && v.decoyHasher == h {
		return v.decoy
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "" // transient: not cached, retried on the next call
	}
	s, err := h.HashPassword(buf)
	if err != nil {
		return "" // transient: not cached, retried on the next call
	}
	v.decoy, v.decoyHasher = s, h
	return s
}

// equalize runs one argon2 verify against the decoy hash, ignoring the result,
// and counts itself in dummyRuns. It is the ONLY thing that makes a miss (or a
// found, for ResolveSubject — S-a2) cost the same class of work as a real
// compare (032a O2-A).
func (v *Verifier) equalize(password string) {
	d := v.decoyHash()
	if d == "" {
		return
	}
	h, err := spi.DefaultHasher()
	if err != nil {
		return
	}
	v.dummyRuns.Add(1)
	_, _ = h.VerifyPassword(d, []byte(password))
}
```

`VerifyPassword` / `ResolveSubject` bodies (data flow, in order):

```go
func (v *Verifier) VerifyPassword(ctx context.Context, tenantID, identifier, password string) (string, error) {
	if identifier == "" || password == "" {
		v.equalize(password)
		return "", contract.ErrInvalidCredentials
	}
	subject, found, err := v.resolveActive(ctx, tenantID, identifier)
	if err != nil {
		return "", err // infrastructure only — deny-closed 500 (never the sentinel)
	}
	if !found {
		v.equalize(password)
		return "", contract.ErrInvalidCredentials
	}
	ok, err := v.creds.Verify(ctx, tenantID, subject, []byte(password))
	switch {
	case errors.Is(err, credentials.ErrNoCredential):
		// §8 Q4 (option A): the no-row branch does ZERO argon2 inside Verify —
		// without this equalize, "exists but has no password" would answer
		// faster than "unknown identifier": a partial enumeration oracle.
		// One decoy verify makes miss, no-credential and mismatch all cost
		// one argon2. ErrNoCredential must never surface.
		v.equalize(password)
		return "", contract.ErrInvalidCredentials
	case err != nil:
		return "", fmt.Errorf("loginverify: password verify: %w", err) // deny-closed 500
	}
	if !ok {
		return "", contract.ErrInvalidCredentials // real argon2 already ran inside Verify
	}
	return subject, nil
}

func (v *Verifier) ResolveSubject(ctx context.Context, tenantID, identifier string) (string, error) {
	if identifier == "" {
		v.equalize("")
		return "", contract.ErrUserNotFound
	}
	subject, found, err := v.resolveActive(ctx, tenantID, identifier)
	if err != nil {
		return "", err
	}
	if !found {
		v.equalize("")
		return "", contract.ErrUserNotFound
	}
	// S-a2 (round-2 finding 2): the found path must ALSO pay one argon2, else
	// not-found is ~100 ms SLOWER than found — a timing oracle. The empty
	// password is fine: argon2 cost is length-invariant at our params.
	v.equalize("")
	return subject, nil
}
```

```go
// resolveActive resolves the identifier against the ACTIVE users only. It
// returns (subject, true, nil) on the first candidate type that matches;
// ( "", false, nil ) when no candidate matches. Normalization failures remove a
// candidate (an unnormalizable input is a miss, not an error).
func (v *Verifier) resolveActive(ctx context.Context, tenantID, identifier string) (string, bool, error) {
	for _, typ := range candidateTypes(identifier) {
		if _, err := identifiers.NormalizeIdentifier(typ, identifier); err != nil {
			continue
		}
		userID, ok, err := v.ids.Lookup(ctx, tenantID, typ, identifier)
		if err != nil {
			return "", false, fmt.Errorf("loginverify: lookup: %w", err)
		}
		if !ok {
			continue
		}
		// The status read MUST run under tenancy.Begin: directory.users is
		// RLS-protected (users_tenant policy on current_setting('app.tenant_id')),
		// and only SET LOCAL sets it (libs/tenancy doc comment: a missing tenant
		// id yields NULL => 0 rows). A bare pool query would return no rows for
		// EVERY user (round-2 finding 1).
		tx, err := tenancy.Begin(ctx, v.pool, tenancy.Tenant{ID: tenantID})
		if err != nil {
			return "", false, fmt.Errorf("loginverify: begin: %w", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		var status string
		err = tx.QueryRow(ctx,
			`SELECT status FROM directory.users WHERE tenant_id = $1 AND id = $2::uuid`,
			tenantID, userID).Scan(&status)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return "", false, nil // identifier row without a user: treat as miss
		case err != nil:
			return "", false, fmt.Errorf("loginverify: status: %w", err)
		}
		if status != "active" {
			return "", false, nil // S-a5: disabled/deleted are indistinguishable from unknown
		}
		return userID, true, nil
	}
	return "", false, nil
}

// candidateTypes classifies the raw input deterministically (032a S-a3). Order
// is significant: the most specific form first, username last (a username may
// legitimately contain '@' or digits — the §8 Q3 write-guard stops NEW
// '@' usernames at EnsureTx, but pre-existing rows must still resolve, so the
// read path stays permissive). NOTE the cross-type collision lockout
// (S-a3, §7 risk R-a2): first hit wins, and a password mismatch does NOT fall
// through to the next candidate — trying remaining types on mismatch would make
// the number of argon2 compares branch-dependent (a timing/work oracle).
func candidateTypes(raw string) []string {
	switch {
	case strings.Contains(raw, "@"):
		return []string{"email", "username"}
	case isPhoneish(raw):
		return []string{"phone", "username"}
	default:
		return []string{"username"}
	}
}

// isPhoneish is a cheap pre-filter only: it decides whether to TRY the phone
// candidate. The authoritative gate is NormalizePhone's E.164 check
// (^\+[1-9][0-9]{6,14}$, internal/identifiers/normalize.go:120-122), so
// human-formatted input like "+1 555 0100" tries phone, fails normalization and
// falls through to username (edge 4). Login accepts E.164 only.
func isPhoneish(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r != '+' && r != ' ' && (r < '0' || r > '9') {
			return false
		}
	}
	return strings.ContainsAny(s, "0123456789")
}
```

```go
// modules/directory/internal/identifiers/errors.go — new sentinel (§8 Q3, work item 5)

// ErrUsernameAtSign is returned by Ensure(username) when the raw value contains
// '@': usernames and the email identifier share the login candidate space, and
// an '@'-shaped username collides with the email class (032a §7 R-a2). Writes
// are closed; NormalizeUsername stays permissive so pre-existing rows keep
// resolving at login and via the SAML subject resolver (031).
var ErrUsernameAtSign = errors.New("identifiers: username may not contain @")
```

```go
// modules/directory/internal/identifiers/store.go — EnsureTx gains the write-only
// guard immediately after normalization (single insert path; admin user-create,
// B4 identifier change and S4 registration all reach it):

func (s *Store) EnsureTx(ctx context.Context, tx pgx.Tx, tenantID, region, userID, typ, raw string, verified bool) error {
	normalized, err := NormalizeIdentifier(typ, raw)
	if err != nil {
		return err
	}
	if typ == "username" && strings.ContainsRune(normalized, '@') {
		return ErrUsernameAtSign // §8 Q3: writes only — reads of existing rows stay permissive
	}
	// … unchanged: pre-check value, username one-per-user, insert …
}
```

```go
// modules/directory/internal/httpapi/support.go — mapIdentifierErr gains one case:

	case errors.Is(err, identifiers.ErrUsernameAtSign):
		return unprocessable("username may not contain @ — @ is reserved for email addresses")
```

Notes for the implementer:
- The status query opens its **own** `tenancy.Begin` tx (same pattern `credentials.Store.Verify`
  uses at `internal/credentials/store.go:96-99`); `identifiers.Lookup` opens its own as well
  (`internal/identifiers/store.go:170`). Each store call is one short self-contained tx — do not
  try to share a tx across them in this slice.
- `credentials.Store.Verify` already opens its own `tenancy.Begin` tx — do not wrap it in another.
- The `identifiers.Store.Lookup` "already normalized" note is respected: `resolveActive` normalizes
  only to *validate* the candidate, then passes the raw string (Lookup normalizes internally,
  `internal/identifiers/store.go:166`).
- Concurrency: `Verifier` is immutable after `New` except the mutex-guarded decoy and the atomic
  counter; safe for concurrent use. First-miss generation storms are serialized by `decoyMu` and
  succeed once.
- `subject` is the directory user id as `text` (uuid string) — the same opaque subject format
  `SetAuthRequestAuthorized` and `webauthn` already use (`internal/webauthn/handler.go:25-26`).
- Logging: this package deliberately contains **no** log calls (S-a6).

### 5.3 Edge cases (enumerated)

1. Empty identifier → uniform failure (equalized). 2. Empty password → uniform failure (equalized;
   no `Verify` call — argon2 cost is length-invariant at our params, so the equalize path matches).
3. Identifier with `@` that is also a valid username but no email row → falls through to the
   `username` candidate. 4. Phone input: **login accepts raw E.164 only** (`+15550100`); a
   human-formatted number like `+1 555 0100` passes `isPhoneish`, fails `NormalizePhone`'s E.164
   check and falls through to the `username` candidate (which then misses). Documented behaviour,
   tested (I3b). 5. Identifier normalizing to an empty/oversized string (`identifiers`
   `ErrTooLong`) → candidate skipped → miss. 6. User `status='disabled'` or `'deleted'` → miss
   (uniform). 7. Identifier row exists, user row missing (data race with deletion) → miss. 8. User
   exists but no `kind='password'` credential → `credentials.Verify` returns
   `(false, credentials.ErrNoCredential)` → **one decoy equalize, then** uniform failure (§8 Q4:
   the branch does zero argon2 internally — without the equalize, a passkey-only or passwordless
   admin-created user answers ~100 ms faster than an unknown identifier, a partial existence
   oracle; pinned by the I11 delta assertion). 9. **Cross-type collision (lockout, risk R-a2)**: user A holds email
   `bob@corp.com`, user B holds username `bob@corp.com` (legal — uniqueness is per
   `(tenant, type, normalized_value)`, `000004_credentials.up.sql:50`). Attempts resolve to A (email
   is tried first); B's password never matches, and there is **no fall-through on mismatch** (that
   would make the compare count branch-dependent — a work/timing oracle). B is locked out of
   *this* identifier by design; the mitigations are (a) the **`@` write-guard** (work item 5, §8 Q3)
     — no *new* `@`-username can be created, so this collision is only reachable by **pre-existing**
     rows, and (b) B retains any other identifier.
   Tested (I18, seeded by direct SQL to simulate a pre-guard row; I19 pins the guard) so the
   posture is pinned, not accidental. 10. DB error at any point → wrapped
   non-sentinel error → caller 500s, deny-closed. 11. No hasher registered (mis-wired composition
   root) → `decoyHash` returns "" and `equalize` degrades to a no-op; verification stays
   deny-closed-correct (never falsely positive); the failure is **not cached** — the next call
   retries generation, so registering the hasher later self-heals (tested I17). 12. Cross-tenant:
   same identifier in tenant B never resolves under tenant A's `tenantID` (RLS + explicit predicate;
   proven by test I8).

## 6. Test plan (enumerated assertions)

**Unit — `internal/loginverify/verify_test.go`** (no DB):
- U1 `candidateTypes("a@b.co") == ["email","username"]`; U2 `candidateTypes("+1 555 0100") ==
  ["phone","username"]`; U3 `candidateTypes("jsmith") == ["username"]`; U4 `candidateTypes("") ==
  ["username"]`; U5 `isPhoneish("123")` true, `isPhoneish("12a")` false, `isPhoneish("+")` false.

**Integration — `internal/loginverify/verify_integration_test.go`** (`//go:build integration`;
`DATABASE_URL`/`CI` gating and the `storeDSN`/`seedTenant`/`seedUser` helpers replicated from
`internal/identifiers/identifiers_integration_test.go:24-60`; password seeding uses
`credentials.Store.SetPassword` (`internal/credentials/store.go:26` — which also enforces the
tenant password policy, so `seedTenant` must insert a tenants row whose `password_policy` parses,
per `000004_credentials.up.sql:11-12`); hashers registered via
`hasher.Register(hasher.ConfigDefault())` as in that test's `init()`. **I9/I10/I14/I17 use ONE
shared `Verifier` instance with non-parallel subtests** (`t.Parallel()` is forbidden in those
subtests) because `dummyRuns` is per-instance):
- I1 email identifier (`u@example.com`) + correct password → `(subject, nil)`, subject equals the
  seeded user id. I2 username identifier + correct password → subject.
- I3 phone identifier seeded in **raw E.164** (`+15550100`) + correct password → subject.
  **I3b** the human-formatted variant `+1 555 0100` → `ErrInvalidCredentials` (edge 4 posture).
- I4 correct identifier + wrong password → `errors.Is(err, contract.ErrInvalidCredentials)`, subject "".
- I5 unknown identifier → `errors.Is(err, contract.ErrInvalidCredentials)` — **the same sentinel value
  as I4** (assert `errors.Is` on the identical package var).
- I6 `status='disabled'` user, correct password → `ErrInvalidCredentials`. I7 `status='deleted'` → same.
- I8 cross-tenant: user seeded in tenant B, `VerifyPassword(ctx, tenantA, …)` → `ErrInvalidCredentials`.
- I9 equalization proof (white-box): `Verifier.dummyRuns` (the `atomic.Int64` field declared in §5.2)
  after I5 (miss) is `1` greater than before; after I4 (wrong password) it is **unchanged** (the real
  argon2 inside `credentials.Verify` is the equalizer there).
- I10 empty identifier / empty password (two cases) → `ErrInvalidCredentials`, `dummyRuns` incremented.
- I11 user with no password credential + correct identifier → `ErrInvalidCredentials`, **`dummyRuns`
  incremented by 1** (§8 Q4 option A: the no-row branch does zero argon2 internally, so the decoy
  verify is what equalizes it against I5's miss — delta 0 here would be the oracle).
- I12 no-PII: every error returned across I4–I11 has `!strings.Contains(err.Error(), identifier)` and
  `!strings.Contains(err.Error(), subject)`.
- I13 `ResolveSubject` known → subject; **I13b** `dummyRuns` incremented on the FOUND path (S-a2:
  both branches pay one argon2 — pins round-2 finding 2's fix).
- I14 unknown → `errors.Is(err, contract.ErrUserNotFound)`, `dummyRuns` incremented; I14b asserts
  the `dummyRuns` delta of I13 (found) **equals** the delta of I14 (miss) — the timing-equality
  contract in test form.
- I15 disabled user → `ErrUserNotFound`.
- I16 closed/invalid pool → non-sentinel error (deny-closed, never `ErrInvalidCredentials`).
- I17 late hasher registration (edge 11): on a `Verifier` whose first `equalize` runs **before**
  `hasher.Register`, `dummyRuns` stays 0 and no panic; after `hasher.Register(hasher.ConfigDefault())`
  the next `equalize` populates the decoy and increments `dummyRuns` (proves failure is retried,
  not cached). Runs in its own test process scope to avoid poisoning the shared registry for other
  tests — construct the pre-registration state via a fresh `Verifier` and `spi` ordering, or (failing
  registry isolation) assert the retry property directly against `decoyHash()`'s return ("" → then
  non-"" after registration).
- I18 cross-type collision posture (edge 9): user A email `bob@corp.com`, user B username
  `bob@corp.com` — **seeded by direct SQL INSERT** (the `@` write-guard, work item 5, makes the row
  un-creatable through `Ensure`; the test simulates a pre-guard/legacy row); 
  `VerifyPassword(ctx, t, "bob@corp.com", bPassword)` → `ErrInvalidCredentials`
  (resolves to A, no fall-through) — pins the documented lockout as intentional.
- I19 `@` write-guard (§8 Q3): `Ensure(ctx, …, "username", "bob@corp.com", true)` →
  `ErrUsernameAtSign`; a follow-up `Lookup(ctx, …, "username", "bob@corp.com")` finds **no row**;
  a `mapIdentifierErr` unit case maps it to 422 with the explanatory message. Reads of a
  pre-guard row still resolve (`NormalizeUsername` stays permissive — the deliberate
  write/read asymmetry).

**Boundary/regression**: existing `make check` boundary test proves authn may import
`modules/directory/contract` (it already does, `modules/authn/internal/mount/mount.go:16`); this
slice adds no new cross-module import at all.

**Verify commands** (recorded in §11 at build time):
`PATH="$PATH:$(go env GOPATH)/bin" make check` and
`DATABASE_URL="postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable" make test-integration`.

**Done-when proof**: I4/I5 returning the identical sentinel + I9 and I13b/I14b equalization counters
(found == miss cost) + I8 cross-tenant isolation — the enumeration-oracle contract is demonstrable,
which is what S2 builds on.

## 7. Consequences, risks & rollback

- **Risk — candidate misclassification** (an email-shaped username never logging in): mitigated by
  trying `username` as the second candidate for every shape (S-a3) and by I1–I3 covering all three
  types. Residual risk accepted; S4's registration writes identifiers with explicit types.
- **Risk — decoy drift (corrected, round-2 finding 4)**: the decoy's cost follows the default
  hasher **at generation time**, not at verification time. Mitigation: `decoyHash` regenerates
  whenever `spi.DefaultHasher()` returns a different instance than the one the decoy was made
  with, so a mid-life `SetDefaultHasher` switch is matched on the next miss; a failed generation
  is retried, never cached, and is asserted by I17. Residual: a miss under a *very slow* operator
  override costs that override's full price by design (that is the point).
- **Risk R-a2 — cross-type collision lockout** (edge 9): a tenant where one user holds an email
  equal to another user's username locks the username-holder out of that identifier, by design
  (no fall-through on mismatch — a compare-count oracle would otherwise leak). Mitigations: the
  **`@` write-guard** closes the class at the source — `EnsureTx` rejects `@`-containing
  usernames (§8 Q3, work item 5), so only **pre-existing** rows can still exhibit the collision;
  the locked-out user retains other identifier types; I18 (legacy-row posture) + I19 (guard)
  pin it. Residual accepted: pre-guard rows are not rewritten (no data migration — pre-production).
- **Risk — status query cost**: one extra single-row PK lookup per candidate hit, inside its own
  short `tenancy.Begin` tx (the same pattern `credentials.Verify` already pays).
- **Rollback**: pure additive slice — revert the commit; no schema, no data, no config, no consumer.
  Nothing outside `modules/directory` changes, so no other module can regress.

## 8. Counter-questions (for the user, one at a time)

- **Q1 — Should login require a *verified* identifier?** Recommended: **no for now** (S-a4).
  Registration (S4) does not yet produce verified identifiers, so enforcing `verified` today would
  reject every self-registered user; the flag exists (`directory.identifiers.verified`) and enforcing
  it becomes a tenant-config key in S4 when verification flows exist. Evidence:
  `internal/identifiers/store.go:31` (`verified` column), `032e` scope.

  **ANSWERED by the user (2026-10-22): no hard requirement — verified-identifier enforcement is a
  *tenant-configurable* setting, and the DEFAULT is to allow non-verified users to log in.**
  Resulting change to this design: **S-a4 amended** — enforcement (when some tenants turn it on) is
  a tenant-config key with default `false`, registered alongside the other authn policy keys (the
  `token.RegisterConfig` pattern, per D-S4); this slice implements only the default posture, so
  **no code changes here** — `loginverify` stays config-free and the seam never reads `verified`.
  The key registration + the `verified` gate inside `VerifyPassword` (reading `tenantconfig.Effective`)
  land with the child that first registers the key (planned: `032e` / S4, together with the
  verification flow that sets the flag). Recorded so the default-off posture is not lost.

  **LANDED 2026-11-17 (`032ea`, S4 first slice): the key is registered.** `authn.login.require_verified_identifier`
  now exists in the `libs/tenantconfig` registry with default `false`, so nothing behaves
  differently. **Enforcement is not built** — no login gate reads it yet: S4 activates accounts
  immediately and writes identifiers at `verified=false` (`032ea` §8 Q5=A), so a gate would reject
  every self-registered user. The gate is carried forward as its own follow-up (index *Out of
  scope*, `032ec` §14 C5), with the `verified` flag and the key both already in place.
- **Q2 — The WebAuthn allow-list existence trade-off?** Options considered:
  **A (recommended → CHOSEN): dummy-challenge on miss** — extend 026c's existing anti-oracle
  pattern (`modules/authn/internal/webauthn/flows.go:267-271`: a resolved subject with no passkey
  still gets a well-formed challenge carrying a random, never-matching credential) up one layer, so
  an **identifier that fails to resolve also gets a well-formed challenge with a random handle +
  dummy credential** instead of an error; timing is already equalized on both branches of
  `ResolveSubject` (S-a2); a failed assertion against the dummy must map to the **uniform**
  credential error (carried into `032c` as an implementation note). With shape, error value and
  timing all uniform, **there is no existence signal left to accept**, and
  `authn.webauthn.allow_list_login` keeps its current default (`true`) — no change to the approved
  `026d` policy registry. **B: accept as-is** (kratos status quo: uniform error + timing only,
  no challenge on miss) — rejected; weaker than our own built pattern. **C: disable allow-list
  login** (discoverable only) — rejected; regresses 026c's shipped security-key capability.
  **Honest residual accepted under A:** allow-list *length* differs (k real credentials vs. one
  dummy) — a weak signal, closeable later by fixed-count padding if ever observed in practice.

  **ANSWERED by the user (2026-10-22): "go with recommended" → Option A.**
  Resulting changes: (1) §4 S-a2 note sharpened — `ResolveSubject`'s consumer posture is the
  dummy-challenge (no challenge withheld on miss); (2) implementation note added for `032c`: the
  S2 passkey challenge resolves the identifier internally and renders the dummy branch on miss, and
  a dummy-assertion failure maps to `contract.ErrInvalidCredentials`-class uniform response;
  (3) no `026d`/`026c` change — this slice's code is untouched.
- **Q3 — Should S4 registration reject `@`-containing usernames?** Recommended: **yes** (mitigates
  R-a2 at the source). A username containing `@` collides with the email candidate class and can
  permanently lock a user out of that identifier (edge 9). Rejecting `@` in usernames at
  registration (and at admin user-create) closes the class without any login-time oracle.
  Alternative: allow them and document the lockout (cost: a support burden with a security smell).

  **ANSWERED by the user (2026-10-22): "yes and add note in ui label why we are doing so."**
  Two directives: (a) reject `@`-containing usernames on every username **write** path, and
  (b) the username input's **UI label/helper text must explain the restriction** (not just fail
  the user at submit). Resulting changes:

  1. **Guard added to this slice (work item 5)** — new sentinel
     `identifiers.ErrUsernameAtSign`, rejected inside `Store.EnsureTx` immediately after
     `NormalizeIdentifier` (`store.go:70`), i.e. the **single insert path** every writer funnels
     through (admin user-create `internal/httpapi/users.go:81` → `EnsureTx`; B4 identifier change;
     S4 registration via the same store). `mapIdentifierErr` (`support.go:131`) gains a case →
     422 `username may not contain @ — @ is reserved for email addresses`.
  2. **Write-path only, deliberately — not in `NormalizeUsername`** (rejected alternative). The
     normalizer is shared with **reads**: `Lookup` (`store.go:165`), the login candidate
     validation in this slice (`resolveActive`), and 031's `subjectresolver` (SAML NameID,
     `resolver.go:74`). Guarding the normalizer would make any **pre-existing** `@`-username
     (dev/legacy rows) unresolvable at login and would turn a valid SAML NameID into a miss —
     read/write validation asymmetry: validate what you write, keep reading what exists.
     Reads stay permissive; only new writes are closed. Edge 3 / the `candidateTypes` comment
     ("a username may legitimately contain '@'") therefore stand unchanged for legacy rows.
  3. **I18 reworked, not deleted** — with the guard, a fresh collision can no longer be *created*
     through `Ensure`; the test seeds user B's `@`-username by **direct SQL INSERT** (a
     pre-guard/legacy row) and still pins the login posture (email wins, no fall-through,
     `ErrInvalidCredentials`). New **I19**: `Ensure("username", "bob@corp.com")` →
     `ErrUsernameAtSign`, no row written; plus a `mapIdentifierErr` unit case asserting the 422
     message.
  4. **UI label note (user directive b)** — `024a` C4 create-user: the `Username` field gains
     helper text *"Can't contain @ — @ is reserved for email addresses (you can sign in with
     either your username or your email)."* applied to md + HTML companions; and `021b` A6
     carries the same helper **if** S4 registration ever renders a username input (A6 today
     collects email only — recorded as a conditional prerequisite for `032e`). B4 needs no
     hint: its username is read-only (always-on, never overwritten — 009 G3).
  5. **Forward note for M4 (not dropped)** — legacy importers (Keycloak/ZITADEL/Kratos) often
     carry **email-shaped usernames**; with the guard, an importer must place such a value in the
     **email** identifier and **synthesize** a non-`@` username. Carried to the M4/SCIM mapping
     design as a required mapping rule; SCIM `userName` obeying the same guard via `Ensure`.
- **Q4 — The no-credential timing hole (implementation-critic BLOCKER #1, 2026-10-22).**
  Found at build: `VerifyPassword`'s no-`password`-credential branch (passkey-only users,
  admin-created without a password — both reachable today) returned the uniform sentinel after
  **zero argon2**, while an unknown identifier paid one decoy verify (`credentials.Verify`
  returned `(false, nil)` on the missing row before touching a hasher) — measured I11 0.01s vs
  I5 0.06s, a partial user-enumeration oracle contradicting the design's own "same class of
  work" promise (`contract/credentials.go`). The design's edge 8/I11 pinned only the error
  value, never the timing. Options: **A (recommended): close it** — `credentials.Store.Verify`
  signals the no-row branch with a `ErrNoCredential` sentinel, `loginverify` runs `equalize`
  on that branch only, I11 gains the delta assertion; costs the §5.1 "no change to
  `internal/credentials`" line (amended) + ~15 lines. Rejected alternative inside A: equalizing
  blindly on every `!ok` would make wrong-password cost 2× argon2 (an oracle in the other
  direction). **B: accept the residual** — document "exists-without-password is timing-visible",
  zero code, leaves a real pre-auth signal for a user class that exists now.

  **ANSWERED by the user (2026-10-22): "go with A".**
  Resulting changes (all applied): (1) `credentials.ErrNoCredential` sentinel + `Verify` returns
  it on the missing row (never surfaced — equalized away in `loginverify`); (2) §5.1 file table
  gains the three `internal/credentials` rows, the "no change" note replaced; (3) §5.2
  `VerifyPassword` gains the `switch` branch; (4) edge 8 + §6 I11 rewritten (delta = 1);
  (5) the two `credentials` integration assertions (`Remove`, `isolation`) now expect the
  sentinel; (6) timing proof recorded — after the fix I5 0.06s / I11 0.06s (equal).

## 9. Self-grill (round 1 — design-grill answers 1–17)

1. **Simplest version**: one interface pair + one internal package; deletable? The `phone` candidate
   could go (S4 has no phone-verified flow yet) — kept because the column exists and I3 is cheap.
2. **Alternatives**: §3 O1/O2/O3 — chosen options state the rejected cost.
3. **10×**: 10× logins ⇒ 2–3 indexed single-row reads + one argon2 per attempt, same as any password
   IdP; the seam adds no per-tenant scans. Bottleneck if any: the extra status lookup (indexed by PK).
4. **Contracts**: no event subject, no OpenAPI, no envelope — nothing versioned (in-process seam;
   the interface itself is the versioned surface and is new).
5. **Immutability**: nothing recorded; read-only against existing tables.
6. **tenant_id + region**: no new rows; every query is tenant-scoped (`tenancy.Begin` / explicit
   predicate on the tenant pool).
7. **PEP/deny-closed**: the directory *is* the authority here; any infrastructure error returns a
   non-sentinel error and the caller must 500 (never "verified") — stated in the interface doc.
8. **Secrets/PII**: passwords only ever enter `credentials.Store.Verify` (never stored/logged);
   errors carry no PII (I12); the decoy is random bytes, not a secret.
9. **Other service's DB**: none — all tables are directory-owned.
10. **Tx + outbox**: no writes ⇒ no outbox obligation.
11. **Layout**: new internal package inside the owning module; root constructor mirrors
    `subject.go`; no new `go.mod`.
12. **SPI seam**: the two interfaces are the consumer-defined contract seam (the architecture's
    chosen pattern for cross-module); the *hasher* remains the `libs/spi` seam and the implementation
    uses it via `spi.DefaultHasher`/PHC demux, so an org swaps KDFs without touching this code.
    Equalization strategy is **sealed** (not pluggable) because a pluggable delay would let an
    deployment silently weaken the uniform-outcome guarantee.
13. **Dependencies**: none added (stdlib + existing pgx/spi).
14. **Minimal diff**: ~250 lines of production Go + tests; preferred deleting nothing (nothing
    duplicated — `Lookup`/`Verify` are reused, not copied).
15. **Demo/verify**: §6 commands + the I4/I5/I9/I14 oracle proofs; rollback §7.
16. **Milestone**: M2.5 reopen slice S1a (parent `032` §2); feeds the Part 3 proof gate.
17. **Extensiveness**: everything a fresh implementer needs is in §5 (signatures verbatim, SQL exact,
    edge cases enumerated, test assertions listed). Nothing left to improvise.

**Round-1 verdict: APPROVED WITH CHANGES** — two corrections were applied before the independent
round; **correction c1 was subsequently shown WRONG by round 2 and reverted** (see §10 C1):
(c1) §5.2 `resolveActive` originally opened its own `tenancy.Begin` tx *and* the status query ran on
the same tx with `SET LOCAL`; this was "simplified" to a bare pool query with an explicit
`tenant_id` predicate — round 2 proved that is a BLOCKER (RLS yields zero rows for every call), so
the doc now runs the status query inside its own `tenancy.Begin` tx.
(c2) edge case 11 (hasher not registered) originally panicked on `spi.DefaultHasher()` error; the
decoy path now degrades to a no-op, retries on the next call, and verification stays deny-closed-correct.

## 10. Independent critic (round 2 — design-critic agent)

Independent `design-critic` round (read-only; quote-backed findings against the doc and the repo).
**Initial verdict: REWORK** — 10 findings (2 BLOCKER, 3 MAJOR, 4 MINOR, 1 NIT). All applied;
the doc now reflects the corrected design. Dispositions:

| # | Sev | Finding (quoted) | Disposition |
| --- | --- | --- | --- |
| C1 | BLOCKER | status query "runs on `v.pool` **outside** `tenancy.Begin` … a bare pool query hits RLS with `current_setting('app.tenant_id', true)` = NULL → no rows … **every** call fails" (verified: `000002:69-71` policy, `tenancy.go:33-34`) | **Applied.** §5.2 `resolveActive` now opens its own `tenancy.Begin` tx for the status read; the false "bare-pool precedent" note is replaced with the tx pattern + rationale comment; §9 c1 retracted. |
| C2 | BLOCKER | "`ResolveSubject` equalizes the miss path but not the found path, creating a ~100 ms existence oracle" — equalize-on-miss-only makes not-found *slower* than found | **Applied.** S-a2 rewritten: both branches run one decoy verify; `ResolveSubject` found path calls `equalize("")` before returning; tests I13b/I14b assert equal `dummyRuns` deltas. |
| C3 | MAJOR | "`decoyHash()` has no call site … `v.decoy` stays `\"\"` forever and every equalize call returns" — the decoy was a dead field | **Applied.** `equalize` now calls `v.decoyHash()` and uses its return; `dummyRuns` incremented there. |
| C4 | MAJOR | "`sync.Once` swallows its error … a transient failure consumes the Once and disables equalization for the entire process lifetime"; decoy-drift claim false for Once | **Applied.** Mutex-guarded generation with retry-on-failure (never cached), regeneration on hasher-instance change (drift detection), I17 tests late registration; §7 risk text corrected. |
| C5 | MAJOR | cross-type collision is "a permanent lockout for a legitimate user, mislabeled as 'data corruption'" | **Applied.** Edge 9 rewritten as the lockout it is (risk R-a2), no-fall-through rationale stated (compare-count oracle), mitigation pushed to S4 registration (new §8 **Q3**), I18 pins the posture. |
| C6 | MINOR | `isPhoneish` accepts spaced input `NormalizePhone` (E.164) rejects — phone candidate always falls through for formatted numbers | **Applied.** Doc comment on `isPhoneish` states E.164-only login; edge 4 rewritten; I3 pinned to raw E.164 + new I3b for the spaced variant. |
| C7 | MINOR | `I9` requires a `dummyRuns atomic.Int64` field absent from the §5.2 struct | **Applied.** Field added to the struct; shared-instance + non-parallel requirement stated for I9/I10/I14/I17. |
| C8 | MINOR | test seeding names `credentials.Store.Set` — method is `SetPassword`, and it enforces the tenant password policy | **Applied.** §6 corrected to `SetPassword` (`credentials/store.go:26`) with the `password_policy` seeding caveat and the `identifiers_integration_test.go:24-60` helper citation. |
| C9 | MINOR | edges 9/11 untested; S-a6 promised logging with no call sites | **Applied.** I17 (decoy retry/late registration) and I18 (collision) added; S-a6 reworded — this slice is logging-free by design, equalization degradation is made observable by test instead. |
| C10 | NIT | stale inline comment in `VerifyPassword` ("normalization input errors → treated as miss below") | **Applied.** Comment removed. |

Re-grill of the changed parts: C1–C10 each map to a localized edit (§4 S-a2/S-a6, §5.2 code,
§5.3 edges 4/9/11, §6 I3b/I9/I13b/I14b/I17/I18, §7 risk text, §8 Q3, §9 retraction). No new
open design questions beyond the three §8 items.

**Round-2 verdict after fixes: APPROVED WITH CHANGES (all applied).**

### 10.1 Addendum — post-round-2 amendment (§8 Q3 answer, 2026-10-22)

The Q3 answer added **work item 5** (the `@` write-guard + UI hint) after round 2, so the critic
did not see it. Self-check of the amendment against design-grill criteria:

1. **Alternative placement rejected with reason**: guarding inside `NormalizeUsername` (one line,
   catches all paths) was weighed against the `EnsureTx` write-guard and **rejected** — the
   normalizer is on the read path too (`Lookup`, `resolveActive`, 031 `subjectresolver`), so it
   would break login and SAML NameID resolution for pre-existing rows; read/write validation
   asymmetry is the standard fix.
2. **Minimal**: ~8 production lines (sentinel + guard + one error-mapping case), no migration, no
   new file beyond what §5.1 already lists.
3. **No oracle added**: the guard runs only on writes (admin/console/registration), never in a
   login-timing-relevant path; the 422 message states a public format rule, not an existence fact.
4. **Nothing dropped**: I18 reworked (not deleted), UI hint recorded in `024a` C4 + `021b` A6
   (conditional), M4 importer consequence carried to the M4 mapping design.
5. **Residual accepted**: pre-guard rows are not migrated (pre-production; only dev data can hold
   an `@`-username).

**Offered to the user at review**: if desired, a third `design-critic` round can be run over just
this amendment (§1 §5.1 §5.3 edge 9 §5.2 guard code §6 I18/I19 §7 R-a2 §10.1) before approval.
**User waived it — approved 2026-10-22.**

## 10.2 Implementation critic (post-build — `implementation-critic` agent)

Read-only review of the built diff (generator ≠ evaluator): verdict **REWORK → 1 BLOCKER +
2 MINOR + 7 NIT, all dispositions applied**.

| # | Sev | Finding (quoted) | Disposition |
| --- | --- | --- | --- |
| 1 | BLOCKER | no-credential branch "costs **zero argon2** while an unknown identifier costs one decoy argon2 … a partial user-enumeration oracle" (verified `store.go:106-107`, measured I11 0.01s vs I5 0.06s) | **→ §8 Q4 (user chose A).** `credentials.ErrNoCredential` + equalize branch in `loginverify`; I11 delta = 1; §5.1/§5.2/edge 8/§6 amended; timing re-measured equal (0.06s/0.06s). |
| 2 | MINOR | I12 no-PII "not applied to I7/I8" | **Applied** — `assertNoPII` added to both subtests. |
| 3 | MINOR | "§11 verify record still empty" | **Applied** — filled below at VERIFY. |
| 4 | NIT | `login.go` import grouping deviates from `subject.go` precedent | **Applied** — regrouped (third-party group first). |
| 5 | NIT | `defer` in the `for` loop of `resolveActive` — safe today, fragile under a future `continue` | **Applied** — invariant comment added (all paths after `Begin` return; do not `continue`). |
| 6 | NIT | I17 mutates the global hasher default with no restore on `Fatalf` | **Applied** — `t.Cleanup` restores `spi.DefaultPasswordHasher`. |
| 7 | NIT | I8 "has no positive control" | **Applied** — same-tenant `VerifyPassword` → `(ub, nil)` asserted first. |
| 8 | NIT | `Ensure` idempotency narrowed for legacy `@`-usernames (guard before the no-op) | **Applied** — documented exception in the `Ensure`/`EnsureTx` doc comments (no writer hits it). |
| 9 | NIT | equalize re-read the default hasher after `decoyHash` (mid-flight switch window) + interface `==` could panic for a future non-comparable hasher type | **Applied** — `equalize` reads the hasher once and passes it to `decoyHashWith`; `sameHasher` guards the comparison with `reflect.Type.Comparable()`. |
| 10 | NIT | §5.1 table omits `internal/httpapi/httpapi_test.go` | **Applied** — row added. |

Integration axis: no contract/event touched, no duplication (reuses `Lookup`/`Normalize*`/
`credentials.Verify`), no file outside `modules/directory`, README documents both seams,
`make check` + `make test-integration` green, the `@` guard breaks no existing caller
(sole writer `httpapi/users.go:81` rolls back the create tx on error — no orphan row).

## 11. Verify record

**Build + verify (2026-10-22, slice S1a):**

| Command | Result |
| --- | --- |
| `PATH="$PATH:$(go env GOPATH)/bin" make check` | **exit 0** (build, vet, lint, boundary, docs-links, unit tests) |
| `DATABASE_URL="postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable" make test-integration` | **exit 0** (39 packages ok, no FAIL) |
| `go test -tags integration -count=1 ./modules/directory/internal/loginverify/` | **ok** — all U1–U5 + I1–I19 PASS (fresh run, `-count=1`), twice consecutively with 0 leftover tenant rows (cleanup verified in SQL) |
| Timing proof (§8 Q4, after the fix) | `I5 unknown-identifier 0.06s` · `I11 no-credential 0.06s` — equal (pre-fix: 0.06s vs 0.01s) |

**Done-when proof**: I4/I5 return the identical `contract.ErrInvalidCredentials`; I9 (miss
delta 1, mismatch delta 0) and I13b/I14b (found delta == miss delta) pin equalization;
I11 delta 1 pins the §8 Q4 no-credential fix; I8 cross-tenant isolation (with positive
control); I19 pins the `@` write-guard with reads staying permissive.

**Boundary**: `make check`'s boundary test green — this slice adds **no** new cross-module
import (authn already imported `directory/contract` at `mount.go:16`).

**Corrections applied post-build** (implementation critic): see §10.2 — BLOCKER #1 fixed via
§8 Q4 (user: option A); MINOR/NIT #2–#10 applied in the same change.
