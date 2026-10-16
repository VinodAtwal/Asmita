package cache

import (
	"context"
	"sync"
	"time"
)

// memory is the built-in default provider: a mutex-guarded map with lazy expiry.
// There is no background janitor — entries are evicted on access or overwrite.
// Memory is bounded by the number of distinct keys (one per tenant for the
// config cache), so this is acceptable for the process lifetime (018 §5.1).
type memory struct {
	mu    sync.RWMutex
	items map[string]entry
	ttl   time.Duration
	nowFn func() time.Time
}

type entry struct {
	val       []byte
	expiresAt time.Time
}

func newMemory(defaultTTL time.Duration) *memory {
	return &memory{
		items: make(map[string]entry),
		ttl:   defaultTTL,
		nowFn: time.Now,
	}
}

func (m *memory) Get(_ context.Context, key string) ([]byte, bool, error) {
	m.mu.RLock()
	e, ok := m.items[key]
	m.mu.RUnlock()
	if !ok {
		return nil, false, nil
	}
	if !e.expiresAt.IsZero() && m.nowFn().After(e.expiresAt) {
		m.mu.Lock()
		delete(m.items, key)
		m.mu.Unlock()
		return nil, false, nil
	}
	return e.val, true, nil
}

func (m *memory) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	if ttl <= 0 {
		ttl = m.ttl
	}
	// Copy so a caller reusing its buffer after Set cannot corrupt the entry.
	cp := make([]byte, len(val))
	copy(cp, val)
	e := entry{val: cp}
	if ttl > 0 {
		e.expiresAt = m.nowFn().Add(ttl)
	}
	m.mu.Lock()
	m.items[key] = e
	m.mu.Unlock()
	return nil
}

func (m *memory) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	delete(m.items, key)
	m.mu.Unlock()
	return nil
}

func (m *memory) Close() error { return nil }
