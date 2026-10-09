package credentials

import (
	"errors"

	"github.com/VinodAtwal/Asmita/modules/directory/internal/passwordpolicy"
)

// ErrNoTenant is returned (deny-closed) when the tenants row for the requested
// tenant is absent under RLS — the store never defaults a missing policy open.
var ErrNoTenant = errors.New("credentials: tenant not found")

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
