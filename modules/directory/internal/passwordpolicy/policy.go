// Package passwordpolicy is the pure, DB-free password-policy engine
// (D011 §3.2). It validates the per-tenant tenants.password_policy JSON
// (deny-closed Parse) and enforces it at set-time; the default is 15/64 with
// the deny-list on (NIST SP 800-63B-4, ASVS 6.2.1/6.2.4/6.2.9, D007 §8).
package passwordpolicy

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

// Policy is the enforced, per-tenant password policy. JSON tags are the
// tenants.password_policy wire shape (validated by Parse).
type Policy struct {
	MinLength int  `json:"min_length"` // single-factor SHALL ≥ 15 (D007); valid range [8, 64]
	MaxLength int  `json:"max_length"` // NIST SHOULD permit ≥ 64; valid range [MinLength, 1024]
	DenyList  bool `json:"deny_list"`  // consult the embedded common-password list at set-time (NIST SHALL)
}

// Default returns the baseline policy: 15/64, deny-list on. This is the single
// source of truth; the migration's column DEFAULT seeds new/legacy rows.
func Default() Policy {
	return Policy{MinLength: 15, MaxLength: 64, DenyList: true}
}

// DefaultJSON returns the canonical tenants.password_policy document. It must
// byte-match the DEFAULT literal in 000004_credentials.up.sql (a unit test
// pins that, TestDefaultJSONMatchesMigration).
func DefaultJSON() json.RawMessage {
	return json.RawMessage(`{"min_length":15,"max_length":64,"deny_list":true}`)
}

// Parse decodes a tenants.password_policy document, deny-closed. Unknown keys
// are rejected; a present key whose value is JSON null, of the wrong type, or
// out of range is an error (null is NOT treated as missing); a missing key
// falls back to Default()'s value so a tenant may override one field.
func Parse(raw json.RawMessage) (Policy, error) {
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return Policy{}, fmt.Errorf("%w: not a JSON object", ErrInvalidPolicy)
	}
	for k := range fields {
		switch k {
		case "min_length", "max_length", "deny_list":
		default:
			return Policy{}, fmt.Errorf("%w: unknown key %q", ErrInvalidPolicy, k)
		}
	}

	p := Default()
	if v, ok := fields["min_length"]; ok {
		if isNull(v) {
			return Policy{}, fmt.Errorf("%w: min_length is null", ErrInvalidPolicy)
		}
		if err := json.Unmarshal(v, &p.MinLength); err != nil {
			return Policy{}, fmt.Errorf("%w: min_length: %v", ErrInvalidPolicy, err)
		}
	}
	if v, ok := fields["max_length"]; ok {
		if isNull(v) {
			return Policy{}, fmt.Errorf("%w: max_length is null", ErrInvalidPolicy)
		}
		if err := json.Unmarshal(v, &p.MaxLength); err != nil {
			return Policy{}, fmt.Errorf("%w: max_length: %v", ErrInvalidPolicy, err)
		}
	}
	if v, ok := fields["deny_list"]; ok {
		if isNull(v) {
			return Policy{}, fmt.Errorf("%w: deny_list is null", ErrInvalidPolicy)
		}
		if err := json.Unmarshal(v, &p.DenyList); err != nil {
			return Policy{}, fmt.Errorf("%w: deny_list: %v", ErrInvalidPolicy, err)
		}
	}

	if p.MinLength < 8 || p.MinLength > 64 {
		return Policy{}, fmt.Errorf("%w: min_length %d out of range [8,64]", ErrInvalidPolicy, p.MinLength)
	}
	if p.MaxLength < p.MinLength || p.MaxLength > 1024 {
		return Policy{}, fmt.Errorf("%w: max_length %d out of range [%d,1024]", ErrInvalidPolicy, p.MaxLength, p.MinLength)
	}
	return p, nil
}

func isNull(v json.RawMessage) bool {
	return string(v) == "null"
}

// Validate returns one error per violated rule (no composition rules — NIST
// SHALL NOT impose any). Lengths count code points, not bytes.
func (p Policy) Validate(password []byte) []error {
	var errs []error
	n := utf8.RuneCount(password)
	if n < p.MinLength {
		errs = append(errs, ErrTooShort)
	}
	if n > p.MaxLength {
		errs = append(errs, ErrTooLong)
	}
	if p.DenyList && CheckDenyList(p, password) {
		errs = append(errs, ErrOnDenyList)
	}
	return errs
}
