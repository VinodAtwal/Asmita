// Package webauthn is the WebAuthn/passkey factor for the authn module: the
// per-tenant RP-ID/scope derivation (026a) and the credential + ceremony store
// (026b). The go-webauthn library and its protocol types appear ONLY inside this
// package (D12 firewall, enforced by scripts/check-boundaries.sh).
package webauthn

import "errors"

var (
	// ErrWebAuthnDisabled is returned when the deployment cannot scope
	// credentials per tenant (path mode, or a non-registrable host).
	ErrWebAuthnDisabled = errors.New("authn/webauthn: disabled for this issuer configuration")
	// ErrInvalidRPID is returned when a derived RP ID is not a valid host.
	ErrInvalidRPID = errors.New("authn/webauthn: derived RP ID is not a valid host")

	// ErrNoCeremony is returned when a ceremony cannot be consumed: unknown
	// challenge, wrong RP ID, wrong kind, or expired (single-use, D3).
	ErrNoCeremony = errors.New("authn/webauthn: no ceremony")
	// ErrNoCredential is a generic not-found for a credential or user handle.
	// It is deliberately identical for every miss so the store is not an oracle
	// (026 D9 fairness/anti-oracle).
	ErrNoCredential = errors.New("authn/webauthn: no credential")
	// ErrCredentialLimit is returned when a subject already holds the maximum
	// number of credentials (026d §7.1 enrolment abuse guard).
	ErrCredentialLimit = errors.New("authn/webauthn: credential limit reached")
	// ErrLabelTooLong is returned when a credential label exceeds
	// LabelMaxRunes (032ec §9 U20). The store rejects rather than truncating:
	// a silently shortened name is a lie about what the user typed. A sentinel
	// (not directory/contract.FieldErrors) keeps the authn store free of the
	// directory's error vocabulary; the form maps it to a 422 field error.
	ErrLabelTooLong = errors.New("authn/webauthn: credential label too long")
)
