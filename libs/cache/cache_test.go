package cache

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestMemoryRoundTrip(t *testing.T) {
	ctx := context.Background()
	c, err := Open(ctx, "", Config{DefaultTTL: time.Minute})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })

	if _, found, err := c.Get(ctx, "missing"); err != nil || found {
		t.Fatalf("Get missing = found %v, err %v; want false, nil", found, err)
	}
	if err := c.Set(ctx, "k", []byte("v"), 0); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, found, err := c.Get(ctx, "k")
	if err != nil || !found || string(got) != "v" {
		t.Fatalf("Get = %q, %v, %v; want v, true, nil", got, found, err)
	}
	if err := c.Delete(ctx, "k"); err != nil {
		t.Fatalf("Delete present: %v", err)
	}
	if _, found, _ := c.Get(ctx, "k"); found {
		t.Fatalf("Get after Delete = found true; want false")
	}
	if err := c.Delete(ctx, "absent"); err != nil {
		t.Fatalf("Delete absent = %v; want nil", err)
	}
}

func TestMemoryTTLExpiry(t *testing.T) {
	ctx := context.Background()
	c, err := Open(ctx, "memory", Config{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	m := c.(*memory)
	base := time.Now()
	m.nowFn = func() time.Time { return base }

	if err := m.Set(ctx, "k", []byte("v"), time.Minute); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if _, found, _ := m.Get(ctx, "k"); !found {
		t.Fatalf("Get before expiry = found false; want true")
	}
	m.nowFn = func() time.Time { return base.Add(2 * time.Minute) }
	if _, found, _ := m.Get(ctx, "k"); found {
		t.Fatalf("Get after expiry = found true; want false")
	}
}

func TestMemoryConcurrent(t *testing.T) {
	ctx := context.Background()
	c, _ := Open(ctx, "", Config{DefaultTTL: time.Minute})
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = c.Set(ctx, "k", []byte("v"), 0)
			_, _, _ = c.Get(ctx, "k")
			_ = c.Delete(ctx, "k")
		}()
	}
	wg.Wait()
}

func TestOpenUnknownProvider(t *testing.T) {
	if _, err := Open(context.Background(), "nope", Config{}); !errors.Is(err, ErrUnknown) {
		t.Fatalf("Open unknown = %v; want ErrUnknown", err)
	}
}

func TestRegisterDuplicate(t *testing.T) {
	p := func(context.Context, Config) (Cache, error) { return newMemory(time.Minute, 0), nil }
	if err := Register("dup-test", p); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := Register("dup-test", p); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("Register dup = %v; want ErrDuplicate", err)
	}
	c, err := Open(context.Background(), "dup-test", Config{})
	if err != nil || c == nil {
		t.Fatalf("Open registered = %v, %v; want non-nil, nil", c, err)
	}
}
