package httpapi

import (
	"net/http"

	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// AdminRoutes builds the 12-route admin table (`036a` §3.6) — same shape as
// directory's router.go: Route{Method, Path, Permission, Handler} with
// chi-style `{param}` paths. cmd/asmita mounts them on the gateway chi router;
// the permission column is the PEP's classification contract (036c §3.4) —
// grant/revoke both classify as role.write (Q5).
func AdminRoutes(cfg Config, deps Deps) []gwycontract.Route {
	h := newHandler(cfg, deps)

	mut := func(method, path, permission string, fn handlerFunc) gwycontract.Route {
		return gwycontract.Route{Method: method, Path: path, Permission: permission,
			Handler: h.idempotent(method+" "+path, fn)}
	}
	read := func(method, path, permission string, fn http.HandlerFunc) gwycontract.Route {
		return gwycontract.Route{Method: method, Path: path, Permission: permission, Handler: fn}
	}

	return []gwycontract.Route{
		read(http.MethodGet, "/admin/v1/roles", "role.read", h.listRoles),
		mut(http.MethodPost, "/admin/v1/roles", "role.write", h.createRole),
		read(http.MethodGet, "/admin/v1/roles/{role}", "role.read", h.getRole),
		mut(http.MethodPatch, "/admin/v1/roles/{role}", "role.write", h.updateRole),
		mut(http.MethodDelete, "/admin/v1/roles/{role}", "role.delete", h.deleteRole),
		mut(http.MethodPost, "/admin/v1/roles/{role}/permissions", "role.write", h.grantPermission),
		mut(http.MethodDelete, "/admin/v1/roles/{role}/permissions/{name}", "role.write", h.revokePermission),
		mut(http.MethodPost, "/admin/v1/roles/{role}/users", "role.write", h.assignUser),
		mut(http.MethodDelete, "/admin/v1/roles/{role}/users/{userID}", "role.write", h.unassignUser),
		mut(http.MethodPost, "/admin/v1/roles/{role}/groups", "role.write", h.assignGroup),
		mut(http.MethodDelete, "/admin/v1/roles/{role}/groups/{groupID}", "role.write", h.unassignGroup),
		read(http.MethodGet, "/admin/v1/permissions", "permission.read", h.listPermissions),
	}
}
