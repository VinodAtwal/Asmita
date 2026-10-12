package directory

import (
	"context"
	"log/slog"
	"time"

	"github.com/VinodAtwal/Asmita/libs/spi"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/outbox"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
	"github.com/jackc/pgx/v5/pgxpool"
)

// OutboxRelay is the exported lifecycle handle for the directory relay.
type OutboxRelay interface{ Run(ctx context.Context) }

// NewOutboxRelay builds the directory relay bound to directory.outbox. The pool
// MUST be the system_batch pool (BYPASSRLS instance job; see design 013 §3.2).
func NewOutboxRelay(pool *pgxpool.Pool, pub spi.Publisher, poll time.Duration, batch int, log *slog.Logger) OutboxRelay {
	return outbox.NewRelay(outbox.NewStore(pool), pub, poll, batch, log)
}

// NewOutboxLagChecker reports directory-outbox pending + dead-letter counts.
func NewOutboxLagChecker(pool *pgxpool.Pool) gwycontract.Checker {
	return outbox.NewLagChecker(outbox.NewStore(pool))
}
