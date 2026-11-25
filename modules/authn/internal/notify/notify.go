// Package notify is the outbound-notification seam behind account recovery
// (032eb D-E8): a structured-log default that never prints a secret, and an
// SMTP implementation selected by env. One consumer today (recovery); promote
// to libs/notify when a second module needs it (E9).
package notify

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// Message is one outbound notification. Body is the fully rendered text and
// CONTAINS the code/link — no implementation may log it (E11).
type Message struct {
	TenantID string
	To       string // recipient address
	Subject  string
	Body     string // text/plain body; never logged
	Type     string // taxonomy for the sink, e.g. "recovery_request"
}

// Notifier delivers one notification. Notify returns nil when the message was
// accepted by the transport OR deliberately dropped by the log default; it
// returns an error only for a real transport failure (E10). The CALLER never
// changes its HTTP response on error — the recovery response is uniform.
type Notifier interface {
	Notify(ctx context.Context, m Message) error
}

// Config is the notifier's env-derived configuration (STRUCTURE §5).
type Config struct {
	Transport string // NOTIFIER_TRANSPORT: "log" (default) | "smtp"
	Addr      string // SMTP_ADDR      host:port
	From      string // SMTP_FROM
	Username  string // SMTP_USERNAME  optional
	Password  string // SMTP_PASSWORD  optional; env-only secret
	Timeout   time.Duration
}

// FromConfig builds the Notifier. Deny-closed: an unknown transport, or
// "smtp" without both SMTP_ADDR and SMTP_FROM, is an error — never a silent
// fallback to the log sink, which would hide a misconfiguration (E10/B).
func FromConfig(c Config, log *slog.Logger) (Notifier, error) {
	if log == nil {
		log = slog.Default()
	}
	if c.Timeout <= 0 {
		c.Timeout = 5 * time.Second
	}
	switch strings.TrimSpace(c.Transport) {
	case "", "log":
		return &Log{log: log}, nil
	case "smtp":
		if c.Addr == "" || c.From == "" {
			return nil, fmt.Errorf("notify: NOTIFIER_TRANSPORT=smtp requires SMTP_ADDR and SMTP_FROM")
		}
		return &SMTP{cfg: c}, nil
	default:
		return nil, fmt.Errorf("notify: NOTIFIER_TRANSPORT %q must be \"log\" or \"smtp\"", c.Transport)
	}
}
