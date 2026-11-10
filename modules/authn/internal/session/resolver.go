package session

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// touchInterval is the GetFresh slide throttle (D7).
const touchInterval = 60 * time.Second

// Resolver resolves the browser session cookie against the store (033 D4).
// It is the production implementation of flows.SessionResolver.
type Resolver struct {
	store  *Store
	log    *slog.Logger
	secure bool // cookie Secure flag (D2) — decides the primary name
}

// NewResolver builds the cookie→session resolver; secure = !cfg.Insecure
// (wiring: session.NewResolver(sessions, log, !cfg.Insecure)).
func NewResolver(store *Store, log *slog.Logger, secure bool) *Resolver {
	return &Resolver{store: store, log: log, secure: secure}
}

// Resolve reads the session cookie (primary name per D2, then siblingName),
// validates its charset, and returns the live session.
//   - no/invalid cookie, unknown row, ended, expired or idle-expired ⇒ (nil, nil)
//   - store fault ⇒ (nil, err) — callers deny on either
func (rs *Resolver) Resolve(r *http.Request) (*Session, error) {
	ctx := r.Context()
	v, ok := CookieValue(r, SessionCookieName(ctx, rs.secure))
	if !ok {
		v, ok = CookieValue(r, siblingName(SessionCookieName(ctx, rs.secure)))
	}
	if !ok || !validSessionID(v) {
		return nil, nil
	}
	sess, err := rs.store.GetFresh(ctx, v, touchInterval)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if !sess.Active || sess.EndedAt != nil || !now.Before(sess.IdleExpiresAt) || !now.Before(sess.ExpiresAt) {
		return nil, nil
	}
	return &sess, nil
}

// Reauthenticate bumps authenticated_at=now for id with the in-tx
// authn.session.step_up audit (D13). No live session ⇒ error (deny).
// Tenant comes from ctx (mount seeds it — same convention as Store.Get).
func (rs *Resolver) Reauthenticate(ctx context.Context, id, action string) error {
	return rs.store.Reauthenticate(ctx, id, action)
}

// EndSession ends id with reason in one tx with its audit (D19). Absent/already
// ended ⇒ nil (idempotent — logout must work without a cookie, CVE-2025-12390).
func (rs *Resolver) EndSession(ctx context.Context, id, reason string) error {
	return rs.store.EndSession(ctx, id, reason)
}
