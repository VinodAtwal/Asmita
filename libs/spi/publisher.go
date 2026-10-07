// Package spi holds seam interfaces + registries (STRUCTURE §1: "spi/ # M0.6
// seam interfaces + registries (defaults live in modules)").
//
// A seam is a narrow extension point: the core depends only on the interface,
// a registry picks the implementation, and a default ships in a module. Override
// = register another implementation + SetDefault; the consumer never changes.
package spi

import (
	"context"
	"fmt"
	"sync"

	"github.com/VinodAtwal/Pramanik/libs/evbus"
)

// Publisher delivers one event to a destination. The relay (modules/audit)
// depends only on this interface — the destination may be an inbox table (the
// broker-less default), NATS, or a webhook hook, without the relay changing.
type Publisher interface {
	Publish(ctx context.Context, e evbus.Event) error
}

// DefaultPublisher is the name of the shipped default publisher (the inbox
// publisher, registered by modules/audit).
const DefaultPublisher = "inbox"

var (
	mu      sync.RWMutex
	pubs    = map[string]Publisher{}
	current = DefaultPublisher
)

// Register adds a named implementation. Registering twice with the same name
// is an error (a seam must fail loudly on ambiguity, never silently replace).
func Register(name string, p Publisher) error {
	mu.Lock()
	defer mu.Unlock()
	if _, ok := pubs[name]; ok {
		return fmt.Errorf("spi: publisher %q already registered", name)
	}
	pubs[name] = p
	return nil
}

// SetDefault makes the named implementation the active one. It must already be
// registered.
func SetDefault(name string) error {
	mu.Lock()
	defer mu.Unlock()
	if _, ok := pubs[name]; !ok {
		return fmt.Errorf("spi: publisher %q not registered", name)
	}
	current = name
	return nil
}

// Default returns the current default Publisher.
func Default() (Publisher, error) {
	mu.RLock()
	defer mu.RUnlock()
	p, ok := pubs[current]
	if !ok {
		return nil, fmt.Errorf("spi: default publisher %q not registered", current)
	}
	return p, nil
}
