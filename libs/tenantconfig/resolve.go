package tenantconfig

import (
	"fmt"
	"time"
)

// Constraint is a profile's bound on one key. Within reports whether a value is
// permitted under this profile (an empty set denies all).
type Constraint struct {
	Bound    any
	Within   func(v any) bool
	Describe string
}

// Profile is a named, versioned, code-defined bundle of bounds. A profile may
// only tighten defaults (D017 §3, §5.2).
type Profile struct {
	Name        string
	Version     int
	Constraints map[Key]Constraint
}

// Constraint returns the profile's bound for a key.
func (p *Profile) Constraint(k Key) (Constraint, bool) {
	if p == nil || p.Constraints == nil {
		return Constraint{}, false
	}
	c, ok := p.Constraints[k]
	return c, ok
}

// Stored is a tenant's persisted selection (decoded from directory.tenant_config).
type Stored struct {
	Profile        string
	ProfileVersion int
	Version        int64
	Capabilities   map[Key]bool
	Policies       map[Key]any
}

// Effective is the resolved, validated config handed to consumers.
type Effective struct {
	TenantID       string
	Region         string
	Profile        string
	ProfileVersion int
	Version        int64
	Capabilities   map[Key]bool
	Policies       map[Key]any
}

// Capability reports an effective boolean capability (false if unset).
func (e Effective) Capability(k Key) bool {
	return e.Capabilities[k]
}

// Policy returns the effective value for a policy key.
func (e Effective) Policy(k Key) (any, bool) {
	v, ok := e.Policies[k]
	return v, ok
}

// Resolve applies the layers in D017 §3 order (secure defaults < profile bounds
// < tenant overrides) and validates every override. A stored value whose key is
// not registered, or whose entry is deprecated/removed, is IGNORED (resolves to
// its default) — never a hard failure — per §5.9. A tenant value that fails its
// validator or exceeds the profile bound is an error (fail closed).
func Resolve(reg *Registry, profile *Profile, stored Stored) (Effective, error) {
	eff := Effective{
		Profile:        "default",
		ProfileVersion: 1,
		Version:        stored.Version,
		Capabilities:   make(map[Key]bool, len(reg.caps)),
		Policies:       make(map[Key]any, len(reg.pols)),
	}
	if profile != nil {
		eff.Profile = profile.Name
		eff.ProfileVersion = profile.Version
	}
	if stored.Profile != "" {
		if profile == nil {
			return Effective{}, fmt.Errorf("%w: profile %q", ErrUnknownKey, stored.Profile)
		}
		if stored.Profile != profile.Name {
			return Effective{}, fmt.Errorf("%w: profile %q", ErrUnknownKey, stored.Profile)
		}
	}

	for k, c := range reg.caps {
		eff.Capabilities[k] = c.Default
	}
	for k, p := range reg.pols {
		eff.Policies[k] = p.Default
	}

	if err := applyProfileBounds(reg, profile, &eff); err != nil {
		return Effective{}, err
	}

	for k, v := range stored.Capabilities {
		if _, ok := reg.Capability(k); !ok {
			continue // removed or unknown key: ignore, keep default (§5.9)
		}
		if c, ok := profile.Constraint(k); ok && c.Within != nil && !c.Within(v) {
			return Effective{}, fmt.Errorf("%w: capability %s", ErrNotPermitted, k)
		}
		eff.Capabilities[k] = v
	}

	for k, v := range stored.Policies {
		def, ok := reg.PolicyDef(k)
		if !ok {
			continue // removed or unknown key: ignore, keep default (§5.9)
		}
		if def.Stability == Deprecated {
			continue // deprecated key: ignore persisted value, resolve to default
		}
		if def.Validate != nil {
			if err := def.Validate(v); err != nil {
				return Effective{}, fmt.Errorf("%w: policy %s: %v", ErrInvalidValue, k, err)
			}
		}
		if c, ok := profile.Constraint(k); ok && c.Within != nil && !c.Within(v) {
			return Effective{}, fmt.Errorf("%w: policy %s", ErrNotPermitted, k)
		}
		eff.Policies[k] = v
	}

	return eff, nil
}

// applyProfileBounds narrows the registry defaults to a profile's bounds BEFORE
// tenant overrides are applied (D017 §3 normative algorithm; invariant 2
// "monotonic tightening"). A default already within its bound is kept; a string
// set default is intersected with the bound; a bounded scalar default is clamped
// to the bound. A bound that cannot be applied to a default is an error: a
// profile must never resolve to a value outside its own bound (fail closed).
func applyProfileBounds(reg *Registry, profile *Profile, eff *Effective) error {
	if profile == nil || profile.Constraints == nil {
		return nil
	}
	for k, c := range profile.Constraints {
		if _, ok := reg.PolicyDef(k); ok {
			nv, ok := narrowWithin(eff.Policies[k], c)
			if !ok {
				return fmt.Errorf("%w: default for %s is outside profile %s", ErrNotPermitted, k, profile.Name)
			}
			eff.Policies[k] = nv
			continue
		}
		if _, ok := reg.Capability(k); ok {
			nv, ok := narrowWithin(eff.Capabilities[k], c)
			if !ok {
				return fmt.Errorf("%w: default for %s is outside profile %s", ErrNotPermitted, k, profile.Name)
			}
			b, _ := nv.(bool)
			eff.Capabilities[k] = b
		}
	}
	return nil
}

// narrowWithin returns v if it already satisfies c, else a value derived from
// the bound that does (taking the tightening path). ok=false means the default
// cannot be reconciled with the bound. c.Bound drives the intersection/clamp;
// c.Within is the predicate that decides whether narrowing is needed.
func narrowWithin(v any, c Constraint) (any, bool) {
	if c.Within != nil && c.Within(v) {
		return v, true
	}
	switch b := c.Bound.(type) {
	case []string:
		vs, ok := v.([]string)
		if !ok {
			return nil, false
		}
		set := make(map[string]struct{}, len(b))
		for _, s := range b {
			set[s] = struct{}{}
		}
		out := make([]string, 0, len(vs))
		for _, s := range vs {
			if _, in := set[s]; in {
				out = append(out, s)
			}
		}
		return out, true
	case int64:
		switch n := v.(type) {
		case int:
			if int64(n) <= b {
				return n, true
			}
			return int(b), true
		case int64:
			if n <= b {
				return n, true
			}
			return b, true
		}
		return nil, false
	case time.Duration:
		d, ok := v.(time.Duration)
		if !ok {
			return nil, false
		}
		if d <= b {
			return d, true
		}
		return b, true
	case bool:
		vb, ok := v.(bool)
		if ok && vb == b {
			return vb, true
		}
		return nil, false
	default:
		return nil, false
	}
}

// ClientResolve applies per-client overrides on top of an Effective, enforcing
// that each client value lies within the tenant's effective bound (D017 §4 D5).
// Unregistered keys deny.
func ClientResolve(reg *Registry, eff Effective, client map[Key]any) (map[Key]any, error) {
	out := make(map[Key]any, len(client))
	for k, v := range client {
		bound, ok := eff.Policies[k]
		if !ok {
			if _, registered := reg.PolicyDef(k); !registered {
				return nil, fmt.Errorf("%w: %s", ErrUnknownKey, k)
			}
			return nil, fmt.Errorf("%w: client %s not bounded by tenant", ErrNotPermitted, k)
		}
		if !subsetOrWithin(v, bound) {
			return nil, fmt.Errorf("%w: client %s", ErrNotPermitted, k)
		}
		out[k] = v
	}
	return out, nil
}

// subsetOrWithin reports whether v is within bound. For string sets it is a
// subset test; for durations/counts it is "no larger" (narrower); for scalars it
// is equality. Unknown type pairs deny.
func subsetOrWithin(v, bound any) bool {
	switch b := bound.(type) {
	case []string:
		vs, ok := v.([]string)
		if !ok {
			return false
		}
		set := make(map[string]struct{}, len(b))
		for _, s := range b {
			set[s] = struct{}{}
		}
		for _, s := range vs {
			if _, ok := set[s]; !ok {
				return false
			}
		}
		return true
	case bool:
		vb, ok := v.(bool)
		return ok && vb == b
	case string:
		vs, ok := v.(string)
		return ok && vs == b
	case int:
		vi, ok := v.(int)
		return ok && vi <= b
	case int64:
		vi, ok := v.(int64)
		return ok && vi <= b
	case time.Duration:
		vd, ok := v.(time.Duration)
		return ok && vd <= b
	default:
		return false // deny-closed: an unhandled type pair is not "within"
	}
}
