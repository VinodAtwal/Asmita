package contract

import (
	"context"
	"encoding/json"
	"errors"
)

// ErrEmailTaken is returned when the tenant already has an ACTIVE user with
// this email. It exists so the ADMIN path can map it to 409; the self-service
// registration path must NOT surface it (D-E6 as answered by §8 Q5 A: the
// duplicate takes the same exit as success — same status, same Location, same
// body, cookie on both — so this error never reaches the response).
var ErrEmailTaken = errors.New("directory: email already in use")

// CreateUserSelfRequest is the registration form body. AppMetadata is
// deliberately ABSENT: no self-service code path can name the field, so a
// registering user cannot write authorization data (D-E4).
type CreateUserSelfRequest struct {
	Email        string          `json:"email"`
	Name         string          `json:"name"`
	Username     string          `json:"username,omitempty"`
	Password     string          `json:"password"`
	UserMetadata json.RawMessage `json:"user_metadata,omitempty"`
}

// UserWriter is the directory-owned write surface for self-service and the
// shared admin spine (D-E1). Every method runs its whole body in ONE
// transaction — user, identifiers, credentials, attributes, outbox and audit
// commit or roll back together (STRUCTURE rules 2/3).
type UserWriter interface {
	// CreateSelf registers a user from A6/A7 in one transaction: validate →
	// conflict check → InsertUser → identifiers (verified=FALSE, D-E5) →
	// SetPasswordTx — ONLY WHEN req.Password != "" (§8 Q2 A: A6's "Use a
	// passkey" branch omits it, so passkey-only signup produces a user with no
	// credentials row; the directory still enforces tenants.password_policy on
	// whatever IS supplied, and the admin path already guards the same way at
	// httpapi/users.go:85) → user_metadata via the active schema → outbox +
	// audit sharing one event_id.
	//
	// A PasswordSet==false user is legitimate: AccountProfile.PasswordSet
	// reports it, B3 renders "set a password", and A11 recovery creates the
	// first credential (032eb §9 Q2).
	//
	// Failures: ErrEmailTaken for a duplicate address (the CALLER decides how
	// to present it — self-registration must stay uniform); a FieldError slice
	// is NOT returned here because attribute validation happens on A7's own
	// submit through AttributeSchema.Validate; every other error is
	// infrastructure (deny-closed, nothing committed). The password appears in
	// no returned error.
	CreateSelf(ctx context.Context, tenantID, region string, req CreateUserSelfRequest) (subject string, err error)

	// UpdateProfile merges input into user_metadata under the active schema.
	// accepted is the merged bag to persist; validation already happened via
	// AttributeSchema.Validate — this method re-runs it deny-closed so a caller
	// cannot skip it. app_metadata is never read or written here.
	UpdateProfile(ctx context.Context, tenantID, region, subject string,
		input map[string]json.RawMessage) (accepted map[string]json.RawMessage, fieldErrs []FieldError, err error)

	// SetPassword replaces the subject's password in one transaction:
	// directory-enforced tenants.password_policy → argon2id hash → outbox +
	// audit. It does NOT touch sessions (the caller owns session containment —
	// authn holds SessionWriter). The plaintext appears in no error or audit row.
	SetPassword(ctx context.Context, tenantID, region, subject, newPassword string) error

	// UpdateName replaces the subject's display name in one transaction:
	// trim → empty check → users.name → outbox + audit. `name` is a RESERVED
	// attribute name (attributeschema), so it can never ride UpdateProfile;
	// this is the only self-service writer for it (032ec §7 B2).
	//
	// Failures: a FieldError slice for an empty name (pointer "/name", the same
	// verdict A6 gives); ErrUserNotFound for an unknown or non-active subject.
	// The audit payload names the field and never the value — a name is PII.
	UpdateName(ctx context.Context, tenantID, region, subject, name string) error

	// AddIdentifier records a PENDING (unverified) identifier for the subject in
	// one transaction: enabled-type check → value conflict check → replace any
	// unverified row of that type → insert verified=FALSE → outbox + audit. The
	// verified row of that type is untouched, so the current username/email/
	// phone keeps working until the change is confirmed (032ec B4).
	//
	// Failures: ErrIdentifierType when the tenant's login policy does not enable
	// the type; ErrIdentifierTaken when the value belongs to ANY user of the
	// tenant (one sentinel for "mine" and "theirs" — the caller must not be able
	// to tell them apart, D-E6); a FieldError slice for a malformed value (the
	// pointer is the form field id, so the caller can anchor its summary).
	AddIdentifier(ctx context.Context, tenantID, region, subject, typ, value string) error

	// ApplyIdentifierChange promotes the subject's pending identifier of that
	// type to verified and DELETES the previously verified one of the same type,
	// in one transaction, then reports the value that was removed so the caller
	// can notify it. An email change also syncs directory.users.email (the
	// canonical contact column) to the new address. It is idempotent for an
	// already-applied pair.
	//
	// ErrNoPending when there is no unverified row of that type for the subject —
	// a caller-visible state, not a silent no-op, so a double submit cannot
	// delete a second identifier.
	ApplyIdentifierChange(ctx context.Context, tenantID, region, subject, typ string) (removed string, err error)

	// Deactivate flips the subject's status to 'disabled' in ONE transaction
	// with the outbox event and the audit row (STRUCTURE rule 3), and is
	// idempotent: an already-disabled subject returns nil with no second event.
	//
	// It does NOT revoke sessions — authn owns containment (032ea §4.2's note
	// applies here too); the caller (flows) pairs it with GlobalRevoker.
	// It returns ErrUserNotFound for an unknown or already-deleted subject: a
	// caller must never treat "no such account" as a successful deactivation.
	Deactivate(ctx context.Context, tenantID, region, subject string) error
}

var (
	// ErrIdentifierTaken is returned when the value already exists on ANY user
	// of the tenant. One sentinel for "mine" and "theirs" — the caller must not
	// be able to tell them apart (D-E6).
	ErrIdentifierTaken = errors.New("directory: identifier already in use")

	// ErrIdentifierType is returned when the type is not in the tenant's
	// enabled_identifier_types.
	ErrIdentifierType = errors.New("directory: identifier type not enabled")

	// ErrNoPending is returned by ApplyIdentifierChange when the subject has no
	// unverified identifier of the requested type (032ec B4).
	ErrNoPending = errors.New("directory: no pending identifier change")
)
