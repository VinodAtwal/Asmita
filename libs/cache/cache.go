// Package cache is a generic key/value cache seam: a narrow interface + a named
// registry + a default in-memory provider. It is infrastructure, not a domain
// SPI, so it lives in its own lib rather than libs/spi (018 §5.1). Values are
// opaque bytes; callers own their serialisation.
package cache

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// DefaultName is the built-in provider resolved by Open when no name is given.
const DefaultName = "memory"

// Cache is the provider seam. Implementations must be safe for concurrent use.
// Get reports found=false (not an error) on a miss; a nil error with found=true
// carries the value. Get/Set/Delete honour ctx cancellation where the backend
// can (Redis); the default in-memory provider is non-blocking and ignores ctx.
// Set copies val; the slice returned by Get must be treated as read-only by the
// caller (mutating it may corrupt shared state in a provider).
type Cache interface {
	Get(ctx context.Context, key string) (val []byte, found bool, err error)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	Close() error
}

// Config is the provider-neutral construction config. Providers read only the
// fields they need; URL is empty for the in-memory default.
type Config struct {
	URL        string
	DefaultTTL time.Duration
	// MaxEntries bounds the built-in memory provider (0 = unbounded, the
	// default). Over the bound, Set evicts expired entries first, then any
	// remaining entries, so the map never grows past the bound. Redis ignores
	// it (server-side eviction owns that bound).
	MaxEntries int
	Log        *slog.Logger
}

// Provider builds a Cache from a Config. Registered by name.
type Provider func(ctx context.Context, cfg Config) (Cache, error)

var (
	// ErrDuplicate is returned by Register for a name already registered.
	ErrDuplicate = errors.New("cache: provider already registered")
	// ErrUnknown is returned by Open for a name that is neither registered nor
	// the built-in default.
	ErrUnknown = errors.New("cache: provider not registered")
)

var (
	mu       sync.RWMutex
	registry = map[string]Provider{}
)

// Register adds a named provider. Registering a name twice fails loudly (never
// silently replace). The built-in "memory" default does not need registering.
func Register(name string, p Provider) error {
	mu.Lock()
	defer mu.Unlock()
	if _, ok := registry[name]; ok {
		return ErrDuplicate
	}
	registry[name] = p
	return nil
}

// Open builds a Cache by name. An empty name resolves to the built-in default.
// An unknown name is an error (deny-closed).
func Open(ctx context.Context, name string, cfg Config) (Cache, error) {
	if name == "" {
		name = DefaultName
	}
	if name == DefaultName {
		return newMemory(cfg.DefaultTTL, cfg.MaxEntries), nil
	}
	mu.RLock()
	p, ok := registry[name]
	mu.RUnlock()
	if !ok {
		return nil, ErrUnknown
	}
	return p(ctx, cfg)
}
