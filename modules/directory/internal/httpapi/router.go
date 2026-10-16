package httpapi

import (
	"net/http"

	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// AdminRoutes returns the directory admin routes (012 §3.1) plus the tenant
// config read/write/export routes (D017 §5.7/G1). Mutations are wrapped in the
// idempotency flow; reads are plain handlers.
func AdminRoutes(cfg Config, deps Deps) []gwycontract.Route {
	h := newHandler(cfg, deps)
	mut := func(method, path string, fn handlerFunc) gwycontract.Route {
		return gwycontract.Route{Method: method, Path: path, Handler: h.idempotent(method+" "+path, fn)}
	}
	read := func(method, path string, fn http.HandlerFunc) gwycontract.Route {
		return gwycontract.Route{Method: method, Path: path, Handler: fn}
	}
	return []gwycontract.Route{
		mut(http.MethodPost, "/admin/v1/users", h.createUser),
		read(http.MethodGet, "/admin/v1/users", h.listUsers),
		read(http.MethodGet, "/admin/v1/users/{id}", h.getUser),
		mut(http.MethodPatch, "/admin/v1/users/{id}", h.updateUser),
		mut(http.MethodDelete, "/admin/v1/users/{id}", h.deleteUser),
		mut(http.MethodPost, "/admin/v1/groups", h.createGroup),
		read(http.MethodGet, "/admin/v1/groups", h.listGroups),
		read(http.MethodGet, "/admin/v1/groups/{id}", h.getGroup),
		mut(http.MethodPatch, "/admin/v1/groups/{id}", h.updateGroup),
		mut(http.MethodDelete, "/admin/v1/groups/{id}", h.deleteGroup),
		mut(http.MethodPost, "/admin/v1/groups/{id}/members", h.addMember),
		read(http.MethodGet, "/admin/v1/groups/{id}/members", h.listMembers),
		mut(http.MethodDelete, "/admin/v1/groups/{id}/members/{userID}", h.revokeMember),
		mut(http.MethodPost, "/admin/v1/attribute-schema", h.publishSchema),
		read(http.MethodGet, "/admin/v1/attribute-schema", h.listSchema),
		read(http.MethodGet, "/admin/v1/attribute-schema/{version}", h.getSchema),
		mut(http.MethodPut, "/admin/v1/tenant-config", h.putTenantConfig),
		read(http.MethodGet, "/admin/v1/tenant-config", h.getTenantConfig),
		read(http.MethodGet, "/admin/v1/tenant-config/export", h.exportTenantConfig),
	}
}
