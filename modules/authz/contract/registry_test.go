package contract

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
)

// U21 (036b §4) — registry proofs, white-box: same-package save/restore of
// current + registry + memo (libs/spi publisher_test.go precedent).

// restoreRegistryState keeps registry mutations from leaking across tests.
func restoreRegistryState(t *testing.T) {
	t.Helper()
	registryMu.Lock()
	prevCurrent := current
	prevReg := map[string]Factory{}
	for k, v := range registry {
		prevReg[k] = v
	}
	prevMemo := map[string]memo{}
	for k, v := range memoBy {
		prevMemo[k] = v
	}
	// Start from a clean slate for the test body.
	current = DefaultChecker
	registry = map[string]Factory{}
	memoBy = map[string]memo{}
	registryMu.Unlock()
	t.Cleanup(func() {
		registryMu.Lock()
		current = prevCurrent
		registry = prevReg
		memoBy = prevMemo
		registryMu.Unlock()
	})
}

type fakeChecker struct{ marker string }

func (f *fakeChecker) Check(context.Context, Principal, string, Resource) (Decision, error) {
	return Decision{}, nil
}

func TestRegistrySemantics(t *testing.T) {
	fake := &fakeChecker{marker: "one"}

	t.Run("default before register errors", func(t *testing.T) {
		restoreRegistryState(t)
		if _, err := Default(); err == nil {
			t.Fatal("Default() before register ⇒ nil error, want error")
		}
	})

	t.Run("duplicate register errors", func(t *testing.T) {
		restoreRegistryState(t)
		if err := Register(DefaultChecker, func() (Checker, error) { return fake, nil }); err != nil {
			t.Fatalf("first Register: %v", err)
		}
		if err := Register(DefaultChecker, func() (Checker, error) { return fake, nil }); err == nil {
			t.Fatal("duplicate Register ⇒ nil error, want error")
		}
	})

	t.Run("set default unknown errors", func(t *testing.T) {
		restoreRegistryState(t)
		if err := SetDefault("nope"); err == nil {
			t.Fatal("SetDefault(unknown) ⇒ nil error, want error")
		}
	})

	t.Run("factory invoked once across two defaults", func(t *testing.T) {
		restoreRegistryState(t)
		var calls atomic.Int64
		if err := Register(DefaultChecker, func() (Checker, error) {
			calls.Add(1)
			return fake, nil
		}); err != nil {
			t.Fatal(err)
		}
		c1, err := Default()
		if err != nil {
			t.Fatalf("Default #1: %v", err)
		}
		c2, err := Default()
		if err != nil {
			t.Fatalf("Default #2: %v", err)
		}
		if n := calls.Load(); n != 1 {
			t.Fatalf("factory invoked %d times across two Default() calls, want 1", n)
		}
		if c1 != c2 {
			t.Fatal("Default() returned different instances — memo broken")
		}
	})

	t.Run("eight concurrent defaults invoke factory once", func(t *testing.T) {
		restoreRegistryState(t)
		var calls atomic.Int64
		want := &fakeChecker{marker: "slow"}
		if err := Register(DefaultChecker, func() (Checker, error) {
			calls.Add(1)
			return want, nil
		}); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := Default(); err != nil {
					t.Errorf("concurrent Default(): %v", err)
				}
			}()
		}
		wg.Wait()
		if n := calls.Load(); n != 1 {
			t.Fatalf("factory invoked %d times under N=8 concurrency, want 1", n)
		}
		got, err := Default()
		if err != nil {
			t.Fatalf("Default(): %v", err)
		}
		if got != Checker(want) {
			t.Fatalf("Default() = %#v, want the registered fake", got)
		}
	})
}
