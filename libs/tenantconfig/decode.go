package tenantconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Bool decodes a JSON raw value into a bool.
func Bool(raw json.RawMessage) (bool, error) {
	var v bool
	if err := json.Unmarshal(raw, &v); err != nil {
		return false, fmt.Errorf("%w: bool: %v", ErrInvalidValue, err)
	}
	return v, nil
}

// Duration decodes a JSON string (Go duration syntax, e.g. "15m") into a
// time.Duration.
func Duration(raw json.RawMessage) (time.Duration, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return 0, fmt.Errorf("%w: duration: %v", ErrInvalidValue, err)
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("%w: duration: %v", ErrInvalidValue, err)
	}
	return d, nil
}

// Strings decodes a JSON array of strings.
func Strings(raw json.RawMessage) ([]string, error) {
	var v []string
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("%w: strings: %v", ErrInvalidValue, err)
	}
	return v, nil
}

// Int decodes a JSON integer.
func Int(raw json.RawMessage) (int, error) {
	var v int
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, fmt.Errorf("%w: int: %v", ErrInvalidValue, err)
	}
	return v, nil
}

// The Decode* adapters below wrap the typed decoders in the
// func(json.RawMessage) (any, error) shape a Policy.Decode expects, so modules
// register a key without hand-rolling a wrapper that can drift (one owner for
// the decode shape).

// DecodeString adapts String to Policy.Decode.
func DecodeString(raw json.RawMessage) (any, error) { return String(raw) }

// DecodeStrings adapts Strings to Policy.Decode.
func DecodeStrings(raw json.RawMessage) (any, error) { return Strings(raw) }

// DecodeInt adapts Int to Policy.Decode.
func DecodeInt(raw json.RawMessage) (any, error) { return Int(raw) }

// DecodeBool adapts Bool to Policy.Decode.
func DecodeBool(raw json.RawMessage) (any, error) { return Bool(raw) }

// DecodeDuration adapts Duration to Policy.Decode.
func DecodeDuration(raw json.RawMessage) (any, error) { return Duration(raw) }

// ValidateBool accepts a boolean; it is the shared validator for bool policies.
func ValidateBool(v any) error {
	if _, ok := v.(bool); !ok {
		return errors.New("must be a boolean")
	}
	return nil
}

// String decodes a JSON string.
func String(raw json.RawMessage) (string, error) {
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", fmt.Errorf("%w: string: %v", ErrInvalidValue, err)
	}
	return v, nil
}

// FromRaw assembles a Stored from plain, already-decoded maps. Consumers that
// hold a typed contract type (e.g. directory/contract.TenantConfig) build the
// plain maps and call this — the lib never imports a module package.
func FromRaw(profile string, profileVersion int, version int64, caps map[string]bool, policies map[string]any) Stored {
	s := Stored{
		Profile:        profile,
		ProfileVersion: profileVersion,
		Version:        version,
		Capabilities:   make(map[Key]bool, len(caps)),
		Policies:       make(map[Key]any, len(policies)),
	}
	for k, v := range caps {
		s.Capabilities[Key(k)] = v
	}
	for k, v := range policies {
		s.Policies[Key(k)] = v
	}
	return s
}
