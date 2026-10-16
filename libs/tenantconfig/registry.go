// Package tenantconfig is the registry and resolution engine for per-tenant
// capability/policy configuration (D017 §5.1). It is stdlib-only and has no
// persistence: modules register their configurable surface, and the composition
// root resolves an Effective config from the tenant's stored selection.
package tenantconfig

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Key names one capability or policy (e.g. "authn.oidc.jwe_id_token").
type Key string

// Stability marks a registry entry's lifecycle. A stored value for a
// deprecated (or removed) key is ignored on read, never a hard failure
// (D017 §5.9).
type Stability string

const (
	Stable       Stability = "stable"
	Experimental Stability = "experimental"
	Deprecated   Stability = "deprecated"
)

var (
	// ErrDuplicateKey is returned when a key is registered twice.
	ErrDuplicateKey = errors.New("tenantconfig: duplicate key")
	// ErrUnknownKey is returned for a key absent from the registry.
	ErrUnknownKey = errors.New("tenantconfig: unknown key")
	// ErrInvalidValue is returned when a value fails its registered validator.
	ErrInvalidValue = errors.New("tenantconfig: invalid value")
	// ErrNotPermitted is returned when a value exceeds its profile/tenant bound.
	ErrNotPermitted = errors.New("tenantconfig: value exceeds bound")
)

// Capability is a named feature toggle with a secure default.
type Capability struct {
	Key         Key
	Default     bool
	Stability   Stability
	Description string
}

// Policy is a typed, validated parameter a tenant sets. Decode turns the stored
// JSON value into the typed value the consumer reads; when nil, the raw JSON is
// decoded into a generic any.
type Policy struct {
	Key       Key
	Default   any
	Decode    func(json.RawMessage) (any, error)
	Validate  func(any) error
	Stability Stability
	Describe  string
}

// Registry holds the declared capability/policy surface. It is not safe for
// concurrent mutation; build it once at startup, then read concurrently.
type Registry struct {
	caps map[Key]Capability
	pols map[Key]Policy
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{caps: map[Key]Capability{}, pols: map[Key]Policy{}}
}

// RegisterCapability adds a capability. A duplicate key (capability or policy)
// is an error.
func (r *Registry) RegisterCapability(c Capability) error {
	if c.Key == "" {
		return fmt.Errorf("%w: empty capability key", ErrInvalidValue)
	}
	if _, ok := r.caps[c.Key]; ok {
		return fmt.Errorf("%w: %s", ErrDuplicateKey, c.Key)
	}
	if _, ok := r.pols[c.Key]; ok {
		return fmt.Errorf("%w: %s", ErrDuplicateKey, c.Key)
	}
	if c.Stability == "" {
		c.Stability = Stable
	}
	r.caps[c.Key] = c
	return nil
}

// RegisterPolicy adds a policy. A duplicate key (capability or policy) is an
// error.
func (r *Registry) RegisterPolicy(p Policy) error {
	if p.Key == "" {
		return fmt.Errorf("%w: empty policy key", ErrInvalidValue)
	}
	if _, ok := r.pols[p.Key]; ok {
		return fmt.Errorf("%w: %s", ErrDuplicateKey, p.Key)
	}
	if _, ok := r.caps[p.Key]; ok {
		return fmt.Errorf("%w: %s", ErrDuplicateKey, p.Key)
	}
	if p.Stability == "" {
		p.Stability = Stable
	}
	r.pols[p.Key] = p
	return nil
}

// Capability looks up a registered capability.
func (r *Registry) Capability(k Key) (Capability, bool) {
	c, ok := r.caps[k]
	return c, ok
}

// PolicyDef looks up a registered policy.
func (r *Registry) PolicyDef(k Key) (Policy, bool) {
	p, ok := r.pols[k]
	return p, ok
}

// Capabilities returns the registered capabilities (unsorted).
func (r *Registry) Capabilities() []Capability {
	out := make([]Capability, 0, len(r.caps))
	for _, c := range r.caps {
		out = append(out, c)
	}
	return out
}

// Policies returns the registered policies (unsorted).
func (r *Registry) Policies() []Policy {
	out := make([]Policy, 0, len(r.pols))
	for _, p := range r.pols {
		out = append(out, p)
	}
	return out
}

// decodeOne turns one stored raw value into its typed value using the policy's
// Decode hook (or a generic JSON decode when none is set).
func (r *Registry) decodeOne(p Policy, raw json.RawMessage) (any, error) {
	dec := p.Decode
	if dec == nil {
		dec = func(b json.RawMessage) (any, error) {
			var any_ any
			if err := json.Unmarshal(b, &any_); err != nil {
				return nil, err
			}
			return any_, nil
		}
	}
	return dec(raw)
}

// DecodePolicies maps stored raw JSON values to typed values using each
// registered policy's Decode hook. Keys not registered, or deprecated, are
// ignored on read (D017 §5.9) — never an error.
func (r *Registry) DecodePolicies(raw map[string]json.RawMessage) (map[Key]any, error) {
	out := make(map[Key]any, len(raw))
	for k, v := range raw {
		p, ok := r.pols[Key(k)]
		if !ok || p.Stability == Deprecated {
			continue
		}
		val, err := r.decodeOne(p, v)
		if err != nil {
			return nil, fmt.Errorf("%w: policy %s: %v", ErrInvalidValue, k, err)
		}
		out[Key(k)] = val
	}
	return out, nil
}

// ValidatePolicies is the write-path counterpart of DecodePolicies (D017 §5.9,
// "writes that add a value for an unknown key still fail closed"): a key that is
// not registered, or is deprecated, is an error; every value must decode and
// pass its validator. It returns the raw values that may be persisted — the
// caller must persist this filtered map, never the request's raw map.
func (r *Registry) ValidatePolicies(raw map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	out := make(map[string]json.RawMessage, len(raw))
	for k, v := range raw {
		p, ok := r.pols[Key(k)]
		if !ok {
			return nil, fmt.Errorf("%w: policy %s", ErrUnknownKey, k)
		}
		if p.Stability == Deprecated {
			return nil, fmt.Errorf("%w: policy %s is deprecated", ErrInvalidValue, k)
		}
		val, err := r.decodeOne(p, v)
		if err != nil {
			return nil, fmt.Errorf("%w: policy %s: %v", ErrInvalidValue, k, err)
		}
		if p.Validate != nil {
			if err := p.Validate(val); err != nil {
				return nil, fmt.Errorf("%w: policy %s: %v", ErrInvalidValue, k, err)
			}
		}
		out[k] = v
	}
	return out, nil
}

// ValidateCapabilities is the write-path capability check: an unregistered or
// deprecated capability key is an error. It returns the values that may be
// persisted.
func (r *Registry) ValidateCapabilities(raw map[string]bool) (map[string]bool, error) {
	out := make(map[string]bool, len(raw))
	for k, v := range raw {
		c, ok := r.caps[Key(k)]
		if !ok {
			return nil, fmt.Errorf("%w: capability %s", ErrUnknownKey, k)
		}
		if c.Stability == Deprecated {
			return nil, fmt.Errorf("%w: capability %s is deprecated", ErrInvalidValue, k)
		}
		out[k] = v
	}
	return out, nil
}
