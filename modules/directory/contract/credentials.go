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

	// VerifyPasswordForSubject compares password against the stored PHC hash of
	// an ALREADY-KNOWN subject (033 D23/O15-A — the step-up re-check: the
	// subject comes from the verified session, so no identifier is resolved).
	// Failures: ErrInvalidCredentials for every authentication failure — wrong
	// password, inactive or unknown subject, no password credential — so the
	// caller cannot distinguish the branches; any other error is infrastructure
	// (deny-closed — never "verified"). The password appears in no error.
	VerifyPasswordForSubject(ctx context.Context, tenantID, subject, password string) error
}
