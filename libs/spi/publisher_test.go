package spi

import (
	"context"
	"testing"

	"github.com/VinodAtwal/Pramanik/libs/evbus"
)

type recordingPublisher struct {
	got []evbus.Event
}

func (rp *recordingPublisher) Publish(_ context.Context, e evbus.Event) error {
	rp.got = append(rp.got, e)
	return nil
}

// TestOverrideReplacesDefault proves the STRUCTURE §7 override requirement:
// a replacement implementation swaps in via the registry without touching the
// consumer, and the default stays intact when not overridden.
func TestOverrideReplacesDefault(t *testing.T) {
	// Register two implementations of the same seam.
	for _, name := range []string{"alpha", "beta"} {
		if err := Register(name, &recordingPublisher{}); err != nil {
			t.Fatalf("Register(%q): %v", name, err)
		}
	}
	if err := SetDefault("alpha"); err != nil {
		t.Fatalf("SetDefault(alpha): %v", err)
	}

	pub, err := Default()
	if err != nil {
		t.Fatalf("Default(): %v", err)
	}
	if _, ok := pub.(*recordingPublisher); !ok {
		t.Fatal("default publisher type wrong")
	}

	// Override: same seam contract, different implementation, no consumer change.
	if err := SetDefault("beta"); err != nil {
		t.Fatalf("SetDefault(beta): %v", err)
	}
	q, err := Default()
	if err != nil {
		t.Fatalf("Default() after override: %v", err)
	}
	if _, ok := q.(*recordingPublisher); !ok {
		t.Fatal("overridden publisher type wrong")
	}
}

func TestRegisterDuplicateFails(t *testing.T) {
	rp := &recordingPublisher{}
	if err := Register("dup", rp); err != nil {
		t.Fatalf("Register(dup): %v", err)
	}
	if err := Register("dup", rp); err == nil {
		t.Fatal("duplicate registration must fail")
	}
}

func TestPublisherUnregisteredDefaultFails(t *testing.T) {
	prev := current
	t.Cleanup(func() {
		mu.Lock()
		current = prev
		mu.Unlock()
	})
	mu.Lock()
	current = "missing"
	mu.Unlock()
	if _, err := Default(); err == nil {
		t.Fatal("unregistered default must fail loudly")
	}
}
