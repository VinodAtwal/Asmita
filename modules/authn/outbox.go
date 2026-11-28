package authn

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/spi"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// OutboxRelay is the exported lifecycle handle for the authn relay. Pump is
// part of it so a caller can drain one batch deliberately (the e2e proofs pump
// twice to show idempotence) instead of only running the loop.
type OutboxRelay interface {
	Run(ctx context.Context)
	Pump(ctx context.Context) error
}

// LogoutDeliverer is outbox.LogoutDeliverer, re-exported so cmd never names an
// internal package type (it only passes the value through).
type LogoutDeliverer = outbox.LogoutDeliverer

// NewOutboxRelay builds store + relay and returns the drain loop. The deliverer
// comes from OPRoutes (the provider that implements it), so every env/test
// process delivers through its own OP — no package-global registry (034a §8
// Q-A8). pub == nil ⇒ fact rows wait (logged); deliveries still run.
func NewOutboxRelay(pool *pgxpool.Pool, pub spi.Publisher, deliverer LogoutDeliverer,
	poll time.Duration, batch int, log *slog.Logger) OutboxRelay {
	return outbox.NewRelay(outbox.NewStore(pool), pub, deliverer, poll, batch, log)
}

// NewOutboxLagChecker reports authn-outbox pending + dead-letter counts.
func NewOutboxLagChecker(pool *pgxpool.Pool) gwycontract.Checker {
	return outbox.NewLagChecker(outbox.NewStore(pool))
}
