package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/VinodAtwal/Asmita/modules/authz/internal/catalog"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// ---------- reads ----------

func (h *handler) listRoles(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q, ae := parseListQuery(r)
	if ae != nil {
		h.writeErr(w, ctx, ae)
		return
	}
	roles, total, err := h.deps.Store.ListRoles(ctx, h.tenant(), q)
	if err != nil {
		h.writeErr(w, ctx, err)
		return
	}
	pv, err := h.deps.Store.PolicyVersion(ctx, h.tenant())
	if err != nil {
		h.writeErr(w, ctx, err)
		return
	}
	out := rolesListResponse{Roles: make([]roleJSON, 0, len(roles)), Total: total, PolicyVersion: pv}
	for _, role := range roles {
		out.Roles = append(out.Roles, roleToJSON(role))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) getRole(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t := h.tenant()
	detail, err := h.deps.Store.GetRole(ctx, t, gwycontract.PathVar(r, "role"))
	if err != nil {
		h.writeErr(w, ctx, err)
		return
	}
	pv, err := h.deps.Store.PolicyVersion(ctx, t)
	if err != nil {
		h.writeErr(w, ctx, err)
		return
	}
	users, err := h.resolveAssignments(ctx, t.ID, detail.Users, h.deps.Principals.Users)
	if err != nil {
		h.writeErr(w, ctx, err)
		return
	}
	groups, err := h.resolveAssignments(ctx, t.ID, detail.Groups, h.deps.Principals.Groups)
	if err != nil {
		h.writeErr(w, ctx, err)
		return
	}
	perms := make([]permissionRef, 0, len(detail.Permissions))
	for _, p := range detail.Permissions {
		perms = append(perms, permissionRef{Name: p.Name, Resource: p.Resource, Description: p.Description})
	}
	writeJSON(w, http.StatusOK, roleDetailResponse{
		Role:          roleToJSON(detail.Role),
		PolicyVersion: pv,
		Permissions:   perms,
		Users:         users,
		Groups:        groups,
	})
}

// resolveAssignments turns store ids into display DTOs through the §3.8
// seam: a key the seam does not return (unknown OR not active) renders as
// Missing:true with an empty name (`036a` §3.6, `024b` orphan row).
func (h *handler) resolveAssignments(
	ctx context.Context,
	tenantID string,
	refs []catalog.AssignmentRef,
	resolve func(context.Context, string, []string) (map[string]directorycontract.PrincipalRef, error),
) ([]assignmentJSON, error) {
	out := make([]assignmentJSON, 0, len(refs))
	if len(refs) == 0 {
		return out, nil
	}
	ids := make([]string, len(refs))
	for i, ref := range refs {
		ids[i] = ref.ID
	}
	resolved, err := resolve(ctx, tenantID, ids)
	if err != nil {
		return nil, err
	}
	for _, ref := range refs {
		p, ok := resolved[ref.ID]
		out = append(out, assignmentJSON{ID: ref.ID, Name: p.Name, Missing: !ok})
	}
	return out, nil
}

// ---------- mutations ----------

func (h *handler) createRole(ctx context.Context, r *http.Request, tx pgx.Tx, body []byte) (int, any, error) {
	var req createRoleRequest
	if err := decodeJSON(body, &req); err != nil {
		return 0, nil, err
	}
	role, err := h.deps.Store.CreateRole(ctx, tx, h.tenant(), catalog.CreateRoleInput{
		Name:        req.Name,
		Description: req.Description,
		Permissions: req.Permissions,
	})
	if err != nil {
		return 0, nil, err
	}
	return http.StatusCreated, roleResponse{Role: roleToJSON(role)}, nil
}

// updateRole is PATCH: decoded into a map first so an explicit null is a
// 400 (null ≠ absent — absent means unchanged, §3.6 edge table), an unknown
// JSON field is ignored (directory struct-decode parity — build decision),
// and `{}` is a no-op 200 handled by the store (no write, no bump, no audit).
func (h *handler) updateRole(ctx context.Context, r *http.Request, tx pgx.Tx, body []byte) (int, any, error) {
	var patch map[string]json.RawMessage
	if err := decodeJSON(body, &patch); err != nil {
		return 0, nil, err
	}
	var in catalog.UpdateRoleInput
	for field, raw := range patch {
		value := string(bytes.TrimSpace(raw))
		switch field {
		case "name", "description":
			if value == "null" {
				return 0, nil, badRequest(field + " must not be null")
			}
			var s string
			if err := json.Unmarshal(raw, &s); err != nil {
				return 0, nil, badRequest(field + " must be a string")
			}
			if field == "name" {
				in.Name = &s
			} else {
				in.Description = &s
			}
		default:
			// Unknown fields ignored (directory decodeJSON parity).
		}
	}
	role, err := h.deps.Store.UpdateRole(ctx, tx, h.tenant(), gwycontract.PathVar(r, "role"), in)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, roleResponse{Role: roleToJSON(role)}, nil
}

func (h *handler) deleteRole(ctx context.Context, r *http.Request, tx pgx.Tx, _ []byte) (int, any, error) {
	if err := h.deps.Store.DeleteRole(ctx, tx, h.tenant(), gwycontract.PathVar(r, "role")); err != nil {
		return 0, nil, err
	}
	return http.StatusNoContent, nil, nil
}

func (h *handler) grantPermission(ctx context.Context, r *http.Request, tx pgx.Tx, body []byte) (int, any, error) {
	var req nameRequest
	if err := decodeJSON(body, &req); err != nil {
		return 0, nil, err
	}
	if req.Name == "" {
		return 0, nil, badRequest("name is required")
	}
	err := h.deps.Store.GrantPermission(ctx, tx, h.tenant(), gwycontract.PathVar(r, "role"), req.Name)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusNoContent, nil, nil
}

func (h *handler) revokePermission(ctx context.Context, r *http.Request, tx pgx.Tx, _ []byte) (int, any, error) {
	err := h.deps.Store.RevokePermission(ctx, tx, h.tenant(),
		gwycontract.PathVar(r, "role"), gwycontract.PathVar(r, "name"))
	if err != nil {
		return 0, nil, err
	}
	return http.StatusNoContent, nil, nil
}

// assignUser runs the §3.8 seam FIRST (F7): existence + active validation
// happens on the directory's own tx before the store mutation is invoked —
// an unknown/inactive id is 404, never a stored orphan.
func (h *handler) assignUser(ctx context.Context, r *http.Request, tx pgx.Tx, body []byte) (int, any, error) {
	var req assignUserRequest
	if err := decodeJSON(body, &req); err != nil {
		return 0, nil, err
	}
	uid, err := uuid.Parse(req.UserID)
	if err != nil {
		return 0, nil, unprocessable("validation failed",
			FieldError{Pointer: "/user_id", Detail: "must be a UUID"})
	}
	refs, err := h.deps.Principals.Users(ctx, h.tenant().ID, []string{uid.String()})
	if err != nil {
		return 0, nil, err
	}
	if _, ok := refs[uid.String()]; !ok {
		return 0, nil, notFound("user not found")
	}
	if err := h.deps.Store.AssignUser(ctx, tx, h.tenant(), gwycontract.PathVar(r, "role"), uid.String()); err != nil {
		return 0, nil, err
	}
	return http.StatusNoContent, nil, nil
}

// unassignUser goes straight to the store (no seam): the row's existence is
// the fact, so an orphaned assignment stays cleanable (build decision).
func (h *handler) unassignUser(ctx context.Context, r *http.Request, tx pgx.Tx, _ []byte) (int, any, error) {
	uid, ae := pathUUID(r, "userID")
	if ae != nil {
		return 0, nil, ae
	}
	if err := h.deps.Store.UnassignUser(ctx, tx, h.tenant(),
		gwycontract.PathVar(r, "role"), uid.String()); err != nil {
		return 0, nil, err
	}
	return http.StatusNoContent, nil, nil
}

func (h *handler) assignGroup(ctx context.Context, r *http.Request, tx pgx.Tx, body []byte) (int, any, error) {
	var req assignGroupRequest
	if err := decodeJSON(body, &req); err != nil {
		return 0, nil, err
	}
	gid, err := uuid.Parse(req.GroupID)
	if err != nil {
		return 0, nil, unprocessable("validation failed",
			FieldError{Pointer: "/group_id", Detail: "must be a UUID"})
	}
	refs, err := h.deps.Principals.Groups(ctx, h.tenant().ID, []string{gid.String()})
	if err != nil {
		return 0, nil, err
	}
	if _, ok := refs[gid.String()]; !ok {
		return 0, nil, notFound("group not found")
	}
	if err := h.deps.Store.AssignGroup(ctx, tx, h.tenant(), gwycontract.PathVar(r, "role"), gid.String()); err != nil {
		return 0, nil, err
	}
	return http.StatusNoContent, nil, nil
}

func (h *handler) unassignGroup(ctx context.Context, r *http.Request, tx pgx.Tx, _ []byte) (int, any, error) {
	gid, ae := pathUUID(r, "groupID")
	if ae != nil {
		return 0, nil, ae
	}
	if err := h.deps.Store.UnassignGroup(ctx, tx, h.tenant(),
		gwycontract.PathVar(r, "role"), gid.String()); err != nil {
		return 0, nil, err
	}
	return http.StatusNoContent, nil, nil
}
