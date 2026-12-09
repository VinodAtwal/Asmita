package contract

import (
	"errors"
	"sync"
)

// Factory builds a Checker. cmd closes over its wired deps (pool, membership
// seam, cache, config). Default invokes the default factory at most once per
// name: the first result (value or error) is memoised, so every consumer
// shares one Checker and one decision cache — a factory that rebuilds per call
// would reset singleflight state and split the cache. Register/SetDefault/Default
// are guarded by one sync.Mutex (the registry + memo maps are read/written
// under it; Default double-checks the memo under the lock before invoking the
// factory, so concurrent first calls still invoke it exactly once).
type Factory func() (Checker, error)

// DefaultChecker is the shipped default (the relational PG PDP; ADR 006 D2).
const DefaultChecker = "postgres"

type memo struct {
	chk Checker
	err error
}

var (
	registryMu sync.Mutex
	registry   = map[string]Factory{}
	memoBy     = map[string]memo{}
	current    = DefaultChecker
)

// Register adds a named implementation. Registering a name twice is an error
// (fail loudly on ambiguity — libs/spi precedent).
func Register(name string, f Factory) error {
	if name == "" || f == nil {
		return errors.New("authz/contract: Register needs a name and a factory")
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, ok := registry[name]; ok {
		return errors.New("authz/contract: already registered: " + name)
	}
	registry[name] = f
	return nil
}

// SetDefault makes the named implementation the active one (must be registered).
func SetDefault(name string) error {
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, ok := registry[name]; !ok {
		return errors.New("authz/contract: unknown checker: " + name)
	}
	current = name
	return nil
}

// Default returns the default Checker, invoking + memoising its factory.
// Unregistered ⇒ error (PEP denies — I7).
func Default() (Checker, error) {
	registryMu.Lock()
	defer registryMu.Unlock()
	if m, ok := memoBy[current]; ok {
		return m.chk, m.err
	}
	f, ok := registry[current]
	if !ok {
		// Not memoised: a lookup failure is not a factory result, and caching
		// it would poison Default() for a Register that arrives later.
		return nil, errors.New("authz/contract: default checker not registered: " + current)
	}
	c, err := f()
	memoBy[current] = memo{chk: c, err: err}
	return c, err
}
