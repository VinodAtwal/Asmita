package cache

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// I11 (036b §4): the Q6=a MaxEntries bound — over-cap Sets evict
// expired-first and hold ≤ MaxEntries.

func TestMemoryMaxEntriesBound(t *testing.T) {
	m := newMemory(time.Minute, 3)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if err := m.Set(ctx, fmt.Sprintf("k%d", i), []byte("v"), time.Minute); err != nil {
			t.Fatalf("Set k%d: %v", i, err)
		}
	}
	m.mu.RLock()
	n := len(m.items)
	m.mu.RUnlock()
	if n > 3 {
		t.Fatalf("len(items) = %d, want ≤ 3", n)
	}
	// The incoming key always survives the eviction.
	if _, found, err := m.Get(ctx, "k4"); err != nil || !found {
		t.Fatalf("last Set key: found=%v err=%v, want present", found, err)
	}
}

func TestMemoryMaxEntriesEvictsExpiredFirst(t *testing.T) {
	m := newMemory(time.Minute, 2)
	ctx := context.Background()
	base := time.Now()
	m.nowFn = func() time.Time { return base }

	// k1 expires in 10ms; k2 lives an hour. Both fill the bound.
	if err := m.Set(ctx, "k1", []byte("a"), 10*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := m.Set(ctx, "k2", []byte("b"), time.Hour); err != nil {
		t.Fatal(err)
	}
	// Advance past k1's expiry: k1 is stale, k2 is live, bound is full.
	m.nowFn = func() time.Time { return base.Add(time.Second) }
	if err := m.Set(ctx, "k3", []byte("c"), time.Hour); err != nil {
		t.Fatal(err)
	}

	if _, found, _ := m.Get(ctx, "k1"); found {
		t.Fatal("expired k1 still present — expired-first eviction did not run")
	}
	if _, found, _ := m.Get(ctx, "k2"); !found {
		t.Fatal("live k2 evicted even though the expired entry freed space")
	}
	if _, found, _ := m.Get(ctx, "k3"); !found {
		t.Fatal("incoming k3 missing")
	}
	m.mu.RLock()
	n := len(m.items)
	m.mu.RUnlock()
	if n > 2 {
		t.Fatalf("len(items) = %d, want ≤ 2", n)
	}
}

func TestMemoryMaxEntriesZeroIsUnbounded(t *testing.T) {
	m := newMemory(time.Minute, 0)
	ctx := context.Background()
	for i := 0; i < 100; i++ {
		if err := m.Set(ctx, fmt.Sprintf("k%d", i), []byte("v"), time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	m.mu.RLock()
	n := len(m.items)
	m.mu.RUnlock()
	if n != 100 {
		t.Fatalf("len(items) = %d, want 100 (default 0 = unbounded)", n)
	}
}
