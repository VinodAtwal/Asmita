package tenantconfig

import (
	"encoding/json"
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
