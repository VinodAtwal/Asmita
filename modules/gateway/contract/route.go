package contract

import "net/http"

// Route is a handler the gateway mounts. Product routes mount via cmd/pramanik
// from M1 (D004 §2.7); M0.7 uses it for the demo probe route. Additive to
// NewRouter — zero routes is the default.
type Route struct {
	Method  string
	Path    string
	Handler http.Handler
}
