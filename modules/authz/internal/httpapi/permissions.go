package httpapi

import (
	"net/http"
)

// listPermissions serves GET /admin/v1/permissions (`036a` §3.6): the 5-row
// permission shape with computed bound_to, total and policy_version.
func (h *handler) listPermissions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q, ae := parseListQuery(r)
	if ae != nil {
		h.writeErr(w, ctx, ae)
		return
	}
	perms, total, err := h.deps.Store.ListPermissions(ctx, h.tenant(), q)
	if err != nil {
		h.writeErr(w, ctx, err)
		return
	}
	pv, err := h.deps.Store.PolicyVersion(ctx, h.tenant())
	if err != nil {
		h.writeErr(w, ctx, err)
		return
	}
	out := permissionsListResponse{
		Permissions:   make([]permissionRow, 0, len(perms)),
		Total:         total,
		PolicyVersion: pv,
	}
	for _, p := range perms {
		out.Permissions = append(out.Permissions, permissionRow{
			Name: p.Name, Resource: p.Resource, Description: p.Description,
			IsSystem: p.IsSystem, BoundTo: p.BoundTo,
		})
	}
	writeJSON(w, http.StatusOK, out)
}
