package outbox

import (
	"context"
	"fmt"

	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// counts is the lag checker's view of the store (two count probes); *Store
// implements it, and the interface lets §4 U7 assert the status ladder without
// a database while NewLagChecker keeps its *Store signature.
type counts interface {
	PendingCount(ctx context.Context) (int, error)
	DeadLetterCount(ctx context.Context) (int, error)
}

// LagChecker reports authn-outbox pending + dead-letter counts (034a §3.7,
// mirror 013 §3.7). Non-critical: a lagging relay delays fan-out but never
// loses data (the business + outbox rows are already durable in one tx).
type LagChecker struct{ store counts }

func NewLagChecker(store *Store) *LagChecker { return &LagChecker{store: store} }

func (*LagChecker) Name() string        { return "authn.outbox.lag" }
func (*LagChecker) Kind() contract.Kind { return contract.KindSubsystem }
func (*LagChecker) Critical() bool      { return false }

// Check: any dead-lettered row => fail; pending > 1000 => degraded; else pass.
func (c *LagChecker) Check(ctx context.Context) contract.Result {
	pending, err := c.store.PendingCount(ctx)
	if err != nil {
		return contract.Result{Status: contract.StatusFail,
			Detail: fmt.Sprintf("outbox query failed: %v", err)}
	}
	dead, err := c.store.DeadLetterCount(ctx)
	if err != nil {
		return contract.Result{Status: contract.StatusFail,
			Detail: fmt.Sprintf("outbox query failed: %v", err)}
	}
	if dead > 0 {
		return contract.Result{Status: contract.StatusFail,
			Detail: fmt.Sprintf("%d dead-lettered authn outbox rows", dead)}
	}
	if pending > 1000 {
		return contract.Result{Status: contract.StatusDegraded,
			Detail: fmt.Sprintf("%d pending authn outbox rows", pending)}
	}
	return contract.Result{Status: contract.StatusPass,
		Detail: fmt.Sprintf("%d pending, 0 dead-lettered", pending)}
}
