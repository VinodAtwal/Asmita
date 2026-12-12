package httpapi

import (
	"net/http"

	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// AdminRoutes returns the directory admin routes (012 §3.1) plus the tenant
// config read/write/export routes (D017 §5.7/G1). Mutations are wrapped in the
// idempotency flow; reads are plain handlers. Every route carries its catalog
// permission (036c §3.4) — the gateway PEP denies any route that does not.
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
		mut(http.MethodPost, "/admin/v1/users", "user.write", h.createUser),
		read(http.MethodGet, "/admin/v1/users", "user.read", h.listUsers),
		read(http.MethodGet, "/admin/v1/users/{id}", "user.read", h.getUser),
		mut(http.MethodPatch, "/admin/v1/users/{id}", "user.write", h.updateUser),
		mut(http.MethodDelete, "/admin/v1/users/{id}", "user.delete", h.deleteUser),
		mut(http.MethodPost, "/admin/v1/groups", "group.write", h.createGroup),
		read(http.MethodGet, "/admin/v1/groups", "group.read", h.listGroups),
		read(http.MethodGet, "/admin/v1/groups/{id}", "group.read", h.getGroup),
		mut(http.MethodPatch, "/admin/v1/groups/{id}", "group.write", h.updateGroup),
		mut(http.MethodDelete, "/admin/v1/groups/{id}", "group.delete", h.deleteGroup),
		mut(http.MethodPost, "/admin/v1/groups/{id}/members", "group.write", h.addMember),
		read(http.MethodGet, "/admin/v1/groups/{id}/members", "group.read", h.listMembers),
		mut(http.MethodDelete, "/admin/v1/groups/{id}/members/{userID}", "group.write", h.revokeMember),
		mut(http.MethodPost, "/admin/v1/attribute-schema", "attribute_schema.write", h.publishSchema),
		read(http.MethodGet, "/admin/v1/attribute-schema", "attribute_schema.read", h.listSchema),
		read(http.MethodGet, "/admin/v1/attribute-schema/{version}", "attribute_schema.read", h.getSchema),
		mut(http.MethodPut, "/admin/v1/tenant-config", "tenant_config.write", h.putTenantConfig),
		read(http.MethodGet, "/admin/v1/tenant-config", "tenant_config.read", h.getTenantConfig),
		read(http.MethodGet, "/admin/v1/tenant-config/export", "tenant_config.read", h.exportTenantConfig),
	}
}
