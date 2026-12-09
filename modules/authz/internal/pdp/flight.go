package pdp

import (
	"context"
	"sync"

	"github.com/VinodAtwal/Asmita/modules/authz/contract"
)

// flight is the in-module singleflight primitive (036b §3.8, Q3=a): a
// map[string]*call guarded by one mutex. The leader computes; waiters share
// the leader's Decision (including error-denies — shared but NOT cached by
// the leader's failure paths). Entries are removed on completion (OPA
// pendingGet semantics). Waiters select on done/ctx.Done so a waiter's own
// deadline denies pdp_timeout while the leader keeps computing. Small-libs
// default (rule 6), zero new deps.
type flight struct {
	mu    sync.Mutex
	calls map[string]*flightCall
}

type flightCall struct {
	done    chan struct{}
	dec     contract.Decision
	waiters int // test instrumentation: proves waiters joined before release (U19/U20)
}

func newFlight() *flight {
	return &flight{calls: map[string]*flightCall{}}
}

// do runs fn as the leader for key, or joins an in-flight leader. ok=false
// means this caller's ctx expired while waiting — the caller denies
// pdp_timeout; the leader keeps computing.
func (f *flight) do(ctx context.Context, key string, fn func() contract.Decision) (contract.Decision, bool) {
	f.mu.Lock()
	if c, ok := f.calls[key]; ok {
		c.waiters++
		f.mu.Unlock()
		select {
		case <-c.done:
			return c.dec, true
		case <-ctx.Done():
			return contract.Decision{}, false
		}
	}
	c := &flightCall{done: make(chan struct{})}
	f.calls[key] = c
	f.mu.Unlock()

	// The deferred cleanup runs even if fn panics: waiters are unblocked with
	// the zero Decision (Allow:false — deny-closed) and the entry never leaks.
	defer func() {
		f.mu.Lock()
		delete(f.calls, key)
		f.mu.Unlock()
		close(c.done)
	}()
	c.dec = fn()
	return c.dec, true
}
