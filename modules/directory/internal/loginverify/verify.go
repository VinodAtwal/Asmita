// Package loginverify implements the directory-owned login checks behind the
// contract seams CredentialVerifier and IdentifierResolver (032a): identifier
// classification, ACTIVE-status gating, argon2 verification and timing
// equalization against an unknown-identifier miss.
package loginverify

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/VinodAtwal/Asmita/libs/spi"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/credentials"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/identifiers"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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
	decoy       string             // PHC hash used for the equalization dummy verify ("" = not generated yet)
	decoyHasher spi.PasswordHasher // hasher the decoy was generated with (drift detection)

	dummyRuns atomic.Int64 // test-visible count of equalization verifies (I9/I10/I14/I17)
}

func New(pool *pgxpool.Pool) *Verifier {
	return &Verifier{ids: identifiers.New(pool), creds: credentials.New(pool), pool: pool}
}

// decoyHashWith returns the decoy PHC hash for hasher h, generating (or
// RE-generating) it when needed. Two properties matter (round-2 findings 3-4):
//   - it is the only caller that populates v.decoy, and equalize() calls it —
//     the decoy can never be a permanently dead field;
//   - a failed generation is NOT cached: the next call retries, so a transient
//     wiring-order bug (hasher registered after first use) self-heals instead of
//     disabling equalization for the process lifetime;
//   - the decoy is regenerated whenever the current default hasher differs from
//     the one it was generated with, so an operator KDF default switch
//     (spi.SetDefaultHasher) is matched on the next miss — no stale constant.
//
// The caller passes its hasher so the verify below uses the very instance that
// generated the decoy (a mid-flight SetDefaultHasher cannot make it verify an
// A-PHC decoy with hasher B).
func (v *Verifier) decoyHashWith(h spi.PasswordHasher) string {
	v.decoyMu.Lock()
	defer v.decoyMu.Unlock()
	if v.decoy != "" && sameHasher(v.decoyHasher, h) {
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

// sameHasher reports whether two hasher interfaces are the same instance
// without panicking on a future registered hasher whose dynamic type is
// non-comparable (a slice/func field): a non-comparable type is treated as
// never-equal, which costs one regeneration — safe, never a panic in the
// auth path.
func sameHasher(a, b spi.PasswordHasher) bool {
	ta, tb := reflect.TypeOf(a), reflect.TypeOf(b)
	if ta == nil || tb == nil || ta != tb || !ta.Comparable() {
		return false
	}
	return a == b
}

// equalize runs one argon2 verify against the decoy hash, ignoring the result,
// and counts itself in dummyRuns. It is the ONLY thing that makes a miss (or a
// found, for ResolveSubject — S-a2) cost the same class of work as a real
// compare (032a O2-A). The hasher is read ONCE: verifying with the same
// instance decoyHash just generated closes the window where an operator
// SetDefaultHasher mid-flight would verify an A-PHC decoy with hasher B.
func (v *Verifier) equalize(password string) {
	h, err := spi.DefaultHasher()
	if err != nil {
		return
	}
	d := v.decoyHashWith(h)
	if d == "" {
		return
	}
	v.dummyRuns.Add(1)
	_, _ = h.VerifyPassword(d, []byte(password))
}

// VerifyPassword implements contract.CredentialVerifier (032a S-a1: one
// uniform sentinel for every authentication failure).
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
		// §8 Q4 (BLOCKER fix): the no-row branch does ZERO argon2 inside
		// Verify — without this equalize, "exists but has no password"
		// (passkey-only / admin-created without password) would answer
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

// VerifyPasswordForSubject implements contract.CredentialVerifier's subject-based
// re-check (033 D23/O15-A): /reauth already knows the subject from the verified
// session, so no identifier is resolved — the user is read by id with the same
// ACTIVE gate, and every failure class still pays one argon2 (equalize) and
// returns the single sentinel.
func (v *Verifier) VerifyPasswordForSubject(ctx context.Context, tenantID, subject, password string) error {
	if subject == "" || password == "" {
		v.equalize(password)
		return contract.ErrInvalidCredentials
	}
	if _, err := uuid.Parse(subject); err != nil {
		v.equalize(password) // an id that can never name a row: unknown-subject class
		return contract.ErrInvalidCredentials
	}
	active, err := v.activeByID(ctx, tenantID, subject)
	if err != nil {
		return err // infrastructure only — deny-closed 500 (never the sentinel)
	}
	if !active {
		v.equalize(password)
		return contract.ErrInvalidCredentials
	}
	ok, err := v.creds.Verify(ctx, tenantID, subject, []byte(password))
	switch {
	case errors.Is(err, credentials.ErrNoCredential):
		v.equalize(password)
		return contract.ErrInvalidCredentials
	case err != nil:
		return fmt.Errorf("loginverify: password verify: %w", err)
	}
	if !ok {
		return contract.ErrInvalidCredentials // real argon2 already ran inside Verify
	}
	return nil
}

// activeByID reads directory.users.status for a known subject under RLS (the
// same tenancy.Begin posture as resolveActive). No row ⇒ false (unknown subject).
func (v *Verifier) activeByID(ctx context.Context, tenantID, subject string) (bool, error) {
	tx, err := tenancy.Begin(ctx, v.pool, tenancy.Tenant{ID: tenantID})
	if err != nil {
		return false, fmt.Errorf("loginverify: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status string
	err = tx.QueryRow(ctx,
		`SELECT status FROM directory.users WHERE tenant_id = $1 AND id = $2::uuid`,
		tenantID, subject).Scan(&status)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("loginverify: status: %w", err)
	}
	return status == "active", nil
}

// ResolveSubject implements contract.IdentifierResolver (032a S-a2: both
// branches pay one argon2, so found and not-found cost the same).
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

// resolveActive resolves the identifier against the ACTIVE users only. It
// returns (subject, true, nil) on the first candidate type that matches;
// ("", false, nil) when no candidate matches. Normalization failures remove a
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
		// EVERY user (round-2 finding 1). INVARIANT: every path after this
		// Begin RETURNS — do not `continue` the candidate loop below the tx,
		// or deferred rollbacks accumulate until function exit.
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
