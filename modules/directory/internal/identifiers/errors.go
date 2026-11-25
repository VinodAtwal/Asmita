package identifiers

import "errors"

// ErrInvalidIdentifier is returned when a raw identifier fails PRECIS
// normalization or its type-specific shape check (deny-closed).
var ErrInvalidIdentifier = errors.New("identifiers: invalid identifier")

// ErrIdentifierTaken is returned when the normalized value is already bound to
// a different user in the tenant.
var ErrIdentifierTaken = errors.New("identifiers: identifier already in use")

// ErrTooShort is returned when a username has fewer than the minimum code
// points. It is deliberately a package-local copy of passwordpolicy's sentinel
// of the same name so neither package imports the other.
var ErrTooShort = errors.New("identifiers: identifier is too short")

// ErrTooLong is returned when an identifier exceeds the byte bound or a
// username exceeds the maximum code points.
var ErrTooLong = errors.New("identifiers: identifier is too long")

// ErrUsernameProtected is returned by Remove(user, "username"): the username is
// the always-on identifier (009 G3, non-removable).
var ErrUsernameProtected = errors.New("identifiers: username is protected and cannot be removed")

// ErrUsernameAlreadySet is returned by Ensure(username) when the user already
// has a different username: Ensure never overwrites (009 G3, one-username
// invariant). Use RemoveAll to release a username.
var ErrUsernameAlreadySet = errors.New("identifiers: user already has a different username")

// ErrUsernameAtSign is returned by Ensure(username) when the raw value contains
// '@': usernames and the email identifier share the login candidate space, and
// an '@'-shaped username collides with the email class (032a §7 R-a2). Writes
// are closed; NormalizeUsername stays permissive so pre-existing rows keep
// resolving at login and via the SAML subject resolver (031).
var ErrUsernameAtSign = errors.New("identifiers: username may not contain @")

// ErrNoPending is returned by PromoteTx when the user has no unverified row of
// the requested type — a caller-visible state (032ec B4), so a double submit
// cannot delete a second identifier.
var ErrNoPending = errors.New("identifiers: no pending identifier change")
