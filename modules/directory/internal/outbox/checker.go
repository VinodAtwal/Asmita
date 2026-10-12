package outbox

import (
	"context"
	"fmt"

	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// LagChecker reports directory-outbox pending + dead-letter counts (013 §3.7).
// Non-critical: a lagging relay delays fan-out but never loses data (the
// business + outbox rows are already durable in one tx).
type LagChecker struct{ store *Store }

func NewLagChecker(store *Store) *LagChecker { return &LagChecker{store: store} }

func (*LagChecker) Name() string        { return "directory.outbox.lag" }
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
			Detail: fmt.Sprintf("%d dead-lettered outbox rows", dead)}
	}
	if pending > 1000 {
		return contract.Result{Status: contract.StatusDegraded,
			Detail: fmt.Sprintf("%d unpublished outbox rows", pending)}
	}
	return contract.Result{Status: contract.StatusPass, Detail: "outbox drained"}
}
