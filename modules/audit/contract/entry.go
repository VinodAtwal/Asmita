// Package contract is the ONLY public surface other modules may import.
// Zero cross-module deps (pure DTOs + interfaces).
package contract

// Entry is the transactional audit+outbox record shape. A business module
// that shares one local tx with the audit module passes an Entry through the
// recorder seam; the audit store writes both rows atomically with the caller's
// business write (STRUCTURE rule 3; D006 §4).
//
// The audit row and the outbox event describe the same fact:
//   - EventID is the outbox event_id (uuidv7), the dedupe key.
//   - Subject is the event subject (`domain.vN.event`), NOT the audited entity.
//   - Entity is the audited subject/target (audit_log.subject column).
type Entry struct {
	EventID  string
	Subject  string // event subject (domain.vN.event)
	Source   string
	Entity   string // audited target
	Action   string
	Actor    string
	CorrID   string
	OpID     string
	TenantID string
	Region   string
	Payload  []byte
	// Outcome is the optional 025 §3 S1 outcome token (success|failure|denied).
	// Empty ⇒ the store derives it at write time (036e §3.7), so no existing
	// writer changes; readers select audit_log.outcome directly.
	Outcome string
}
