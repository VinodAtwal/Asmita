package contract

import (
	"context"
	"errors"
)

// ErrUserNotFound is returned when no directory user matches the subject key.
var ErrUserNotFound = errors.New("directory: user not found")

// UserResolver resolves a directory user from a **subject key** — the generic
// "which user does this external identity belong to?" lookup. The SAML Service
// Provider is the first consumer (M2.6, `031` D11); SCIM and the legacy
// importers (M4) are the next. It is deliberately narrow: one lookup, no
// listing, no writes — the directory owns users, so every other module
// consumes this contract instead of reading its tables (STRUCTURE rule 2).
//
// The **trust rule lives here, not in the caller**: a subject key resolves
// against directory-controlled identity only — the canonical email, the login
// identifiers, and the admin-owned `app_metadata`. The user-editable
// `user_metadata` is never searched: a match there would be an impersonation
// path (M1.3's trust split: a user may edit their own metadata).
type UserResolver interface {
	// ResolveBySubjectKey returns the subject (the directory user's id) of
	// the tenant's non-deleted user whose subject key equals value.
	//
	// The key "email" is the canonical email, "username" and "phone" are
	// login identifiers, and any other key is an `app_metadata` attribute.
	// It returns ErrUserNotFound when no user matches.
	ResolveBySubjectKey(ctx context.Context, tenantID, key, value string) (subject string, err error)
}
