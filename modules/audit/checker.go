package audit

import (
	"context"
	"fmt"

	"github.com/VinodAtwal/Pramanik/modules/gateway/contract"
)

// OutboxLagChecker reports whether the relay has drained outbox (D006 §1,
// D004 §2.5 "M0.7 outbox-lag"). Non-critical: a lagging relay delays fan-out
// but never loses data (write + outbox rows are already durable in one tx).
type OutboxLagChecker struct {
	store *Store
}

func NewOutboxLagChecker(store *Store) contract.Checker {
	return &OutboxLagChecker{store: store}
}

func (c *OutboxLagChecker) Name() string        { return "audit.outbox.lag" }
func (c *OutboxLagChecker) Kind() contract.Kind { return contract.KindSubsystem }
func (c *OutboxLagChecker) Critical() bool      { return false }

func (c *OutboxLagChecker) Check(ctx context.Context) contract.Result {
	pending, err := c.store.PendingOutboxCount(ctx)
	if err != nil {
		return contract.Result{Status: contract.StatusFail, Detail: fmt.Sprintf("outbox query failed: %v", err)}
	}
	if pending > 0 {
		return contract.Result{
			Status: contract.StatusDegraded,
			Detail: fmt.Sprintf("%d unpublished outbox rows", pending),
		}
	}
	return contract.Result{Status: contract.StatusPass, Detail: "outbox drained"}
}
