package contract

import (
	"context"
	"time"
)

// DeviceInfo is parsed user-agent/device metadata (PII-minimised).
type DeviceInfo struct {
	Family     string // "Chrome"
	OS         string // "Windows"
	DeviceType string // "desktop" | "mobile" | "tablet" | "bot" | "unknown"
	Browser    string
	Mobile     bool
}

// Location is an approximate location (PII).
type Location struct {
	Country string // ISO-3166 alpha-2, e.g. "DE"
	City    string // e.g. "Berlin"
}

// SessionSummary is the read model for the B8 sessions list.
type SessionSummary struct {
	ID         string
	Current    bool
	Device     DeviceInfo
	Location   *Location // nil when disabled/unavailable ⇒ render "Unknown"
	LastActive time.Time
	IssuedAt   time.Time
	AAL        int
	AMR        []string
}

// GrantSummary is the read model for the B9 connected apps list.
type GrantSummary struct {
	ClientID     string
	ClientName   string
	Scopes       []string
	AuthorizedAt time.Time
	LastUsedAt   *time.Time
}

// SessionReader is the consumption surface for M2.5 pages.
type SessionReader interface {
	ListSessions(ctx context.Context, subject string) ([]SessionSummary, error)
	ListGrants(ctx context.Context, subject string) ([]GrantSummary, error)
}

// SessionWriter is the revocation surface for M2.5 pages (023c).
type SessionWriter interface {
	Revoke(ctx context.Context, subject, sessionID string) error
	RevokeAllOthers(ctx context.Context, subject, currentSessionID string) error
	RevokeGrant(ctx context.Context, subject, clientID string) error
}
