package spi

import (
	"fmt"
	"sync"
)

// PasswordHasher hashes and verifies passwords. Encoded strings are
// self-describing PHC strings ($algorithm$params$salt$digest) — algorithm +
// cost params travel with the hash, so a registry default change never orphans
// existing hashes (D011 §3.3).
type PasswordHasher interface {
	HashPassword(password []byte) (string, error)
	VerifyPassword(encoded string, password []byte) (bool, error)
}

// DefaultPasswordHasher is the name of the shipped default hasher (argon2id,
// registered by modules/directory).
const DefaultPasswordHasher = "argon2id"

var (
	hasherMu      sync.RWMutex
	hashers       = map[string]PasswordHasher{}
	hasherCurrent = DefaultPasswordHasher
)

// RegisterHasher adds a named implementation. Registering twice with the same
// name is an error (fail loudly on ambiguity, never silently replace).
func RegisterHasher(name string, h PasswordHasher) error {
	hasherMu.Lock()
	defer hasherMu.Unlock()
	if _, ok := hashers[name]; ok {
		return fmt.Errorf("spi: password hasher %q already registered", name)
	}
	hashers[name] = h
	return nil
}

// SetDefaultHasher makes the named implementation the active one. It must
// already be registered.
func SetDefaultHasher(name string) error {
	hasherMu.Lock()
	defer hasherMu.Unlock()
	if _, ok := hashers[name]; !ok {
		return fmt.Errorf("spi: password hasher %q not registered", name)
	}
	hasherCurrent = name
	return nil
}

// DefaultHasher returns the current default PasswordHasher.
func DefaultHasher() (PasswordHasher, error) {
	hasherMu.RLock()
	defer hasherMu.RUnlock()
	h, ok := hashers[hasherCurrent]
	if !ok {
		return nil, fmt.Errorf("spi: default password hasher %q not registered", hasherCurrent)
	}
	return h, nil
}

// LookupHasher returns the named implementation for verification demux: the
// stored PHC string names its own algorithm, so a future default switch still
// verifies rows written by a different hasher (D011 §3.3). Unknown name is an
// error (deny-closed).
func LookupHasher(name string) (PasswordHasher, error) {
	hasherMu.RLock()
	defer hasherMu.RUnlock()
	h, ok := hashers[name]
	if !ok {
		return nil, fmt.Errorf("spi: password hasher %q not registered", name)
	}
	return h, nil
}
