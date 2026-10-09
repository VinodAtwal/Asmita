package contract

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// PathVar returns a chi path parameter by name for the route the request
// matched (e.g. PathVar(r, "id") for "/admin/v1/users/{id}"). Handlers must use
// this helper instead of importing chi so product modules stay decoupled from
// the router implementation.
func PathVar(r *http.Request, name string) string {
	return chi.URLParam(r, name)
}
