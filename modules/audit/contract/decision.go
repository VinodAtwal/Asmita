package contract

import "context"

// DecisionAuditor records one authorization-decision fact (036e §3.3) with NO
// caller transaction: enforcement points (the gateway PEP; directory read-path
// redaction in 036d) run on requests that hold no business write, so unlike
// AuditRecorder the store owns the whole insert — one statement, one implicit
// tx (STRUCTURE rule 3's atomicity goal, satisfied by the statement itself).
// It is satisfied by *audit.Store. Consumers inject it; the audit schema never
// crosses the boundary (STRUCTURE rule 2).
//
// Contract (deny-closed on the WRITE, never on the REQUEST):
//   - the implementation returns any insert error to the caller;
//   - the caller decides how to degrade — the PEP logs and continues (036e §3.4);
//   - a nil DecisionAuditor is legal: the caller skips the row (wiring gaps
//     are caught by the integration proof, not by failing requests).
type DecisionAuditor interface {
	RecordDecision(ctx context.Context, e Entry) error
}
