package contract

import (
	"context"
	"errors"
	"net/http"
	"sync"
)

// LocationResolver resolves an approximate location for a request.
// It must never be used for authentication decisions.
type LocationResolver interface {
	// Resolve returns an approximate location or nil; never precise coordinates.
	Resolve(ctx context.Context, r *http.Request) (*Location, error)
}

var (
	mu        sync.RWMutex
	registry  = make(map[string]func() LocationResolver)
	resolvers = make(map[string]LocationResolver)
)

// DefaultLocationResolver is the name of the built-in default resolver.
const DefaultLocationResolver = "trusted-header"

func register(name string, f func() LocationResolver) error {
	if f == nil {
		return errors.New("contract: nil location resolver factory")
	}
	mu.Lock()
	defer mu.Unlock()
	if _, exists := registry[name]; exists {
		return errors.New("contract: duplicate location resolver " + name)
	}
	registry[name] = f
	return nil
}

// RegisterLocationResolver registers a named resolver factory.
func RegisterLocationResolver(name string, f func() LocationResolver) error {
	return register(name, f)
}

// NewLocationResolver returns the resolver for name; "" selects the default.
func NewLocationResolver(name string) (LocationResolver, error) {
	if name == "" {
		name = DefaultLocationResolver
	}
	mu.RLock()
	r, ok := resolvers[name]
	if ok {
		mu.RUnlock()
		return r, nil
	}
	f, ok := registry[name]
	mu.RUnlock()
	if !ok {
		return nil, errors.New("contract: unknown location resolver " + name)
	}
	r = f()
	mu.Lock()
	if existing, ok := resolvers[name]; ok {
		r = existing
	} else {
		resolvers[name] = r
	}
	mu.Unlock()
	return r, nil
}
