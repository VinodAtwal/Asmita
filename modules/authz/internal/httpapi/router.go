package httpapi

import (
	"net/http"

	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// AdminRoutes builds the 12-route admin table (`036a` §3.6) — same shape as
// directory's router.go: Route{Method, Path, Handler} with chi-style
// `{param}` paths. cmd/asmita mounts them on the gateway chi router.
func AdminRoutes(cfg Config, deps Deps) []gwycontract.Route {
	h := newHandler(cfg, deps)

	mut := func(method, path string, fn handlerFunc) gwycontract.Route {
		return gwycontract.Route{Method: method, Path: path, Handler: h.idempotent(method+" "+path, fn)}
	}
	read := func(method, path string, fn http.HandlerFunc) gwycontract.Route {
		return gwycontract.Route{Method: method, Path: path, Handler: fn}
	}

	return []gwycontract.Route{
		read(http.MethodGet, "/admin/v1/roles", h.listRoles),
		mut(http.MethodPost, "/admin/v1/roles", h.createRole),
		read(http.MethodGet, "/admin/v1/roles/{role}", h.getRole),
		mut(http.MethodPatch, "/admin/v1/roles/{role}", h.updateRole),
		mut(http.MethodDelete, "/admin/v1/roles/{role}", h.deleteRole),
		mut(http.MethodPost, "/admin/v1/roles/{role}/permissions", h.grantPermission),
		mut(http.MethodDelete, "/admin/v1/roles/{role}/permissions/{name}", h.revokePermission),
		mut(http.MethodPost, "/admin/v1/roles/{role}/users", h.assignUser),
		mut(http.MethodDelete, "/admin/v1/roles/{role}/users/{userID}", h.unassignUser),
		mut(http.MethodPost, "/admin/v1/roles/{role}/groups", h.assignGroup),
		mut(http.MethodDelete, "/admin/v1/roles/{role}/groups/{groupID}", h.unassignGroup),
		read(http.MethodGet, "/admin/v1/permissions", h.listPermissions),
	}
}
