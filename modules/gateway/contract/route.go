package contract

import "net/http"

// Route is a handler the gateway mounts. Product routes mount via cmd/asmita
// from M1 (D004 §2.7); M0.7 uses it for the demo probe route. Additive to
// NewRouter — zero routes is the default.
type Route struct {
	Method  string
	Path    string
	Handler http.Handler
	// Permission is the catalog action gating this route (e.g. "user.write";
	// 036c §3.4). Empty with Exempt=false ⇒ unclassified ⇒ the PEP denies (403).
	Permission string
	// Exempt declares a route the PEP does not RBAC-gate (036c §3.4 exempt
	// list). Permission and Exempt are mutually exclusive: both set ⇒ deny
	// (ambiguous classification, 036c D2).
	Exempt bool
}
