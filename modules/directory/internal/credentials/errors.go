package credentials

import (
	"errors"

	"github.com/VinodAtwal/Asmita/modules/directory/internal/passwordpolicy"
)

// ErrNoTenant is returned (deny-closed) when the tenants row for the requested
// tenant is absent under RLS — the store never defaults a missing policy open.
var ErrNoTenant = errors.New("credentials: tenant not found")

// ErrNoCredential is returned by Verify when the user has no 'password'
// credential row. It exists so the login seam (032a) can timing-equalize the
// no-credential branch against a miss — without it the branch costs zero
// argon2 while a miss costs one, a partial user-enumeration oracle (032a
// §8 Q4). It must NEVER be surfaced to a caller's caller: map it to the
// uniform authentication outcome after equalizing; every other Verify error
// stays infrastructure (deny-closed 500).
var ErrNoCredential = errors.New("credentials: no password credential")

// ErrInvalidPolicy is returned when the tenant's password_policy document
// cannot be parsed (deny-closed: never fall back to a default policy).
var ErrInvalidPolicy = errors.New("credentials: invalid password policy")

// Policy sentinels are re-exported so callers of the store have a single
// import surface (the store returns the passwordpolicy errors directly).
var (
	ErrTooShort   = passwordpolicy.ErrTooShort
	ErrTooLong    = passwordpolicy.ErrTooLong
	ErrOnDenyList = passwordpolicy.ErrOnDenyList
)
