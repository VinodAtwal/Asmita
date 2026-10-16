// Package jose is the engine-independent JOSE algorithm registry (D016 §7.14):
// JWT format/algorithm policy is data. SupportsJWS answers whether an
// asymmetric JWS algorithm is allowed by the shipped policy.
package jose

import (
	"errors"
	"strings"
)

var (
	ErrUnsupportedAlg    = errors.New("authn: unsupported jose algorithm")
	ErrUnsupportedFormat = errors.New("authn: unsupported token format")
)

var jwsAlgs = map[string]struct{}{
	"EDDSA": {},
	"RS256": {},
	"RS384": {},
	"RS512": {},
	"ES256": {},
	"ES384": {},
	"ES512": {},
	"PS256": {},
	"PS384": {},
	"PS512": {},
}

// SupportsJWS reports whether the algorithm is in the allow-list (asymmetric
// only; no HS*). The check is case-insensitive to be robust against metadata.
func SupportsJWS(alg string) bool {
	if alg == "" {
		return false
	}
	a := strings.ToUpper(strings.TrimSpace(alg))
	if strings.HasPrefix(a, "HS") {
		return false
	}
	_, ok := jwsAlgs[a]
	return ok
}
