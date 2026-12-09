// Package contract is the authz module's only cross-module surface: the
// AuthZEN-shaped Check seam (M3.2, `036b` §3.2) plus its named registry.
// Nothing here touches a database or a pool — cmd wires the implementation
// (NewPGChecker) and registers it under DefaultChecker.
package contract

import "context"

// Principal is the AuthZEN subject {type,id}, e.g. {"user", <uuid>}.
type Principal struct{ Type, ID string }

// Resource is the AuthZEN resource {type,id}. Type comes from the catalog's
// resource column; v1 evaluation is action-only (036b B5), but Resource still
// enters the cache key so instance-scope work later does not redesign keys.
type Resource struct{ Type, ID string }

// Decision is one evaluation outcome. Reason is local only — it feeds M3.5's
// audit mapping and never leaves the process (not on the wire).
type Decision struct {
	Allow         bool   // false on deny AND on any internal failure (deny-always, I7)
	Reason        string // local only — never leaves the process (not on the wire)
	PolicyVersion int64  // catalog version this decision was computed against (SD2)
}

// Checker answers one AuthZEN-shaped evaluation. It NEVER returns a non-nil
// error for a deny; an error is reserved for caller misuse (empty args),
// and even then the PEP treats it as deny.
type Checker interface {
	Check(ctx context.Context, principal Principal, action string, resource Resource) (Decision, error)
}
