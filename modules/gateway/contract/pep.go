package contract

import (
	"context"
	"net/http"
)

// Principal is the verified identity the PEP authorizes (036c §3.5).
// SessionID is optional and was widened by 036e (§8 Q8 = b) — the path the
// original F4 comment pre-authorizes ("if M3.5's decision audit needs the sid,
// it widens this struct in its own design"). The session id IS the session
// cookie value (resolver.go:36-43 → GetFresh(id)) — a live credential, so it
// reaches ONLY the decision payload and is never copied into a log line
// (036e C8). "" for non-session carriers (CLI, future bearer/mTLS).
type Principal struct {
	Subject   string // directory user id — the catalog's principal id
	SessionID string // optional live session id; payload-only downstream
}

// PrincipalResolver turns a request's verified carrier into a Principal.
// Contract (deny-closed):
//   - (nil, nil) ⇒ no live principal      ⇒ the PEP answers 401
//   - (nil, err) ⇒ resolution fault       ⇒ the PEP answers 401 (logged; never fail-open)
//   - (p, nil)   ⇒ authenticated principal ⇒ the PEP proceeds to Check
type PrincipalResolver interface {
	ResolvePrincipal(r *http.Request) (*Principal, error)
}

type principalCtxKey struct{}

// WithPrincipal seeds the verified principal for downstream consumers: the
// PEP's own decision row (036e §3.3) and the handlers' mutation Actor (036e
// §3.6 — the 036c Q8(a) deferral landing there). Subject and the optional
// SessionID both travel; the session id is a live credential and reaches only
// the decision payload, never a log line (036c F4, annotated 036e §8 Q8 = b).
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalCtxKey{}, p)
}

// PrincipalFrom returns the seeded principal; ok=false outside a gated route
// (CLI, seeds, exempt routes) — callers keep their existing fallback.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalCtxKey{}).(Principal)
	return p, ok
}
