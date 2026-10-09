package contract

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// AuditRecorder records an audit-only fact (no outbox event) on the caller's
// transaction. It is satisfied by *audit.Store (D008 §3). Callers share ONE
// local tx with their business write (STRUCTURE rule 3); the recorder never
// opens its own connection for the write path (D006 §4).
type AuditRecorder interface {
	RecordAudit(ctx context.Context, tx pgx.Tx, e Entry) error
}
