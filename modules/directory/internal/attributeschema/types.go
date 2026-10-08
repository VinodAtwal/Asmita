package attributeschema

import (
	"encoding/json"
	"regexp"
	"time"
)

// Size/depth caps (010 §3.4 rule 5, decision L1 — final values; user Q13/Q14).
const (
	// MaxDepth is the deepest value nesting accepted by ValidateBag.
	MaxDepth = 4

	// DefaultMaxLength is the max_length applied when an attribute declares no
	// max_length; it is ALSO the hard ceiling — Compile rejects any declared
	// max_length > DefaultMaxLength (010 Q13), so a tenant can never reopen the
	// unbounded-input hole D008 threat-row-5 exists to close.
	DefaultMaxLength = 2048

	// MaxBagSize is the per-bag encoded-size cap in bytes.
	MaxBagSize = 32 * 1024
)

// Bag is the jsonb column an attribute lives in (010 §3.2).
type Bag string

const (
	BagUserMetadata Bag = "user_metadata"
	BagAppMetadata  Bag = "app_metadata"
)

func (b Bag) String() string { return string(b) }

// Principal is who may read/write an attribute (010 §3.2). Defaults applied at
// Compile: WritableBy defaults to PrincipalAdmin; ReadableBy defaults to
// WritableBy (Keycloak: edit implies view).
type Principal string

const (
	PrincipalAdmin Principal = "admin"
	PrincipalSelf  Principal = "self"
	PrincipalNone  Principal = "none"
)

func (p Principal) String() string { return string(p) }

func parsePrincipal(s string) (Principal, bool) {
	switch Principal(s) {
	case PrincipalAdmin, PrincipalSelf, PrincipalNone:
		return Principal(s), true
	}
	return "", false
}

// Kind is the compiled attribute kind (010 §3.2). array = array of strings
// (KindArrayString); enum = closed string set declared via rules.enum.
type Kind string

const (
	KindString      Kind = "string"
	KindEmail       Kind = "email"
	KindPhone       Kind = "phone"
	KindNumber      Kind = "number"
	KindBoolean     Kind = "boolean"
	KindDate        Kind = "date"
	KindURI         Kind = "uri"
	KindEnum        Kind = "enum"
	KindArrayString Kind = "array"
)

func (k Kind) String() string { return string(k) }

func parseKind(s string) (Kind, bool) {
	switch Kind(s) {
	case KindString, KindEmail, KindPhone, KindNumber, KindBoolean,
		KindDate, KindURI, KindEnum, KindArrayString:
		return Kind(s), true
	}
	return "", false
}

// Rules is the compiled, enforced rule set (010 §3.4). MaxLength is always
// resolved at Compile (DefaultMaxLength when undeclared).
type Rules struct {
	MaxLength   int
	MinLength   int
	Pattern     *regexp.Regexp
	PatternText string
	Enum        []string
	MinNumber   json.Number
	MaxNumber   json.Number
	MinDate     time.Time
	MaxDate     time.Time
	MaxItems    int
	UniqueItems bool
}

// Attr is one compiled attribute (010 §3.2/§3.4). Read-only after Compile.
type Attr struct {
	Name                string
	Bag                 Bag
	Kind                Kind
	Required, Sensitive bool
	WritableBy          Principal
	ReadableBy          Principal
	DisplayName         string
	Description         string
	Rules               Rules
	Default             json.RawMessage // nil when undeclared
}

// Schema is the compiled form of a spec document (010 §3.2): attributes in
// declaration order (Keycloak guiOrder precedent). Read-only after Compile;
// ValidateBag is goroutine-safe (rule 8).
type Schema struct {
	Attributes []*Attr
}
