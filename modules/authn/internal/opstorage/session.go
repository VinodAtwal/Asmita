// The session-end notifier seam (023c §7.1, critic M6): `opstorage` ends
// sessions (rotation eraser, SessionWriter ops) but must not import the
// provider that owns the back-channel fan-out. The interface is declared by
// the consumer and implemented by the provider.
package opstorage

import "context"

// SessionEndNotifier is implemented by the OIDC provider. It is called AFTER
// the ending transaction has committed, MUST be non-blocking and MUST NOT
// report failures to the caller — containment is already durable.
type SessionEndNotifier interface {
	SessionEnded(ctx context.Context, tenant, sessionID, subject string)
}

// SetNotifier wires the back-channel fan-out (nil ⇒ no fan-out).
func (s *Storage) SetNotifier(n SessionEndNotifier) {
	s.notifier = n
}

// notifySessionEnded fans out after COMMIT; a nil notifier or an empty id list
// is a no-op.
func (s *Storage) notifySessionEnded(ctx context.Context, tenant string, sessionIDs []string, subject string) {
	if s.notifier == nil {
		return
	}
	for _, id := range sessionIDs {
		s.notifier.SessionEnded(ctx, tenant, id, subject)
	}
}
