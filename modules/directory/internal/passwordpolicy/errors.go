package passwordpolicy

import "errors"

// ErrTooShort is returned when a password has fewer code points than the
// tenant policy's MinLength (NIST SP 800-63B-4 rule 4: count code points).
var ErrTooShort = errors.New("password policy: password is too short")

// ErrTooLong is returned when a password has more code points than the tenant
// policy's MaxLength.
var ErrTooLong = errors.New("password policy: password is too long")

// ErrOnDenyList is returned when DenyList is enabled and the whole password
// matches an entry in the embedded common-password list (ASVS 6.2.4).
var ErrOnDenyList = errors.New("password policy: password is on the common-password deny-list")

// ErrInvalidPolicy is returned by Parse for any malformed or out-of-range
// tenants.password_policy document (deny-closed: unknown keys, null values,
// wrong types, and out-of-range bounds are all rejections, never defaults).
var ErrInvalidPolicy = errors.New("password policy: invalid policy document")
