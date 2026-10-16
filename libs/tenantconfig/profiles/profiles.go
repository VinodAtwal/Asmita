// Package profiles ships the code-defined configuration profiles that bound a
// tenant's capability/policy selection (D017 §5.2). A profile may only tighten
// registry defaults; it can never widen them.
package profiles

import (
	"fmt"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
)

// Names of the shipped profiles.
const (
	NameDefault = "default"
	NameFIPS    = "fips-140-3"
	NameGDPR    = "gdpr-eu"
)

// subsetWithin constrains a []string policy to a fixed allow-list.
func subsetWithin(allowed ...string) func(any) bool {
	set := make(map[string]struct{}, len(allowed))
	for _, a := range allowed {
		set[a] = struct{}{}
	}
	return func(v any) bool {
		vals, ok := v.([]string)
		if !ok {
			return false
		}
		for _, s := range vals {
			if _, ok := set[s]; !ok {
				return false
			}
		}
		return true
	}
}

// atMost constrains an ordered scalar (duration/count) to no more than bound.
// The bound type selects the comparison: a time.Duration bound compares against
// a duration value; an int64 bound compares against an integer count.
func atMost(bound any) func(any) bool {
	return func(v any) bool {
		switch b := bound.(type) {
		case time.Duration:
			d, ok := v.(time.Duration)
			return ok && d <= b
		case int64:
			switch n := v.(type) {
			case int:
				return int64(n) <= b
			case int64:
				return n <= b
			default:
				return false
			}
		default:
			return false
		}
	}
}

// Default is the empty bound: every registry default and any registered value
// the policy validator accepts is permitted.
var Default = &tenantconfig.Profile{Name: NameDefault, Version: 1}

// FIPS140_3 bounds JOSE algorithm policy to the FIPS-approved subset. EdDSA is
// excluded pending security sign-off (D017 §13 Q6); a tenant that needs EdDSA
// uses the default profile.
var FIPS140_3 = &tenantconfig.Profile{
	Name:    NameFIPS,
	Version: 1,
	Constraints: map[tenantconfig.Key]tenantconfig.Constraint{
		"authn.token.jws_algs": {
			Bound:    []string{"RS256", "RS384", "RS512", "ES256", "ES384", "ES512"},
			Within:   subsetWithin("RS256", "RS384", "RS512", "ES256", "ES384", "ES512"),
			Describe: "FIPS 186-5 approved JWS signature algorithms",
		},
		"authn.token.jwe_algs": {
			Bound:    []string{"RSA-OAEP-256", "ECDH-ES"},
			Within:   subsetWithin("RSA-OAEP-256", "ECDH-ES"),
			Describe: "FIPS-approved JWE key-management algorithms",
		},
		"authn.token.jwe_encs": {
			Bound:    []string{"A128GCM", "A256GCM"},
			Within:   subsetWithin("A128GCM", "A256GCM"),
			Describe: "FIPS-approved JWE content-encryption algorithms",
		},
	},
}

// GDPREU bounds session lifetime for data-minimisation. It tightens only; a
// tenant may still choose a shorter lifetime.
var GDPREU = &tenantconfig.Profile{
	Name:    NameGDPR,
	Version: 1,
	Constraints: map[tenantconfig.Key]tenantconfig.Constraint{
		"authn.session.access_ttl": {
			Bound:    time.Hour,
			Within:   atMost(time.Hour),
			Describe: "GDPR-EU: access-token lifetime bounded (≤ 1h)",
		},
		"authn.session.refresh_ttl": {
			Bound:    24 * time.Hour,
			Within:   atMost(24 * time.Hour),
			Describe: "GDPR-EU: refresh-token lifetime bounded (≤ 24h)",
		},
	},
}

var registry = map[string]*tenantconfig.Profile{
	NameDefault: Default,
	NameFIPS:    FIPS140_3,
	NameGDPR:    GDPREU,
}

// Lookup returns the profile by name. An unknown profile is an error — the
// caller must deny, never fall back to default (D017 §5.9).
func Lookup(name string) (*tenantconfig.Profile, error) {
	if name == "" {
		return Default, nil
	}
	p, ok := registry[name]
	if !ok {
		return nil, fmt.Errorf("%w: profile %q", tenantconfig.ErrUnknownKey, name)
	}
	return p, nil
}
