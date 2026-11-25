package notify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
)

// Log is the deny-closed default: it records that a notification was
// attempted and DROPS it. It never prints To, Subject or Body (E11/A).
type Log struct{ log *slog.Logger }

// Notify records one metadata-only warning. The rendered message is discarded:
// a deployment with no transport still answers uniformly (E10/A).
func (l *Log) Notify(ctx context.Context, m Message) error {
	l.log.WarnContext(ctx, "notify: delivery dropped — no transport configured",
		"tenant_id", m.TenantID,
		"type", m.Type,
		"transport", "log",
		"recipient_fp", Fingerprint(m.To), // sha256[:12] hex — correlatable, not reversible
		"body_bytes", len(m.Body),
	)
	return nil // the request proceeds uniformly (E10/A)
}

// Fingerprint returns the first 12 hex chars of SHA-256(s) so an operator can
// correlate repeats of one address without the address ever being logged.
func Fingerprint(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:12]
}
