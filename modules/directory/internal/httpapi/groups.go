package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (h *handler) createGroup(ctx context.Context, _ *http.Request, tx pgx.Tx, body []byte) (int, any, func(context.Context), error) {
	var req contract.CreateGroupRequest
	if err := decodeJSON(body, &req); err != nil {
		return 0, nil, nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return 0, nil, nil, unprocessable("validation failed",
			FieldError{Pointer: "/name", Detail: "must not be empty"})
	}
	rawID, err := ids.New()
	if err != nil {
		return 0, nil, nil, err
	}
	gid, err := uuid.Parse(rawID)
	if err != nil {
		return 0, nil, nil, err
	}
	if err := h.deps.Store.InsertGroup(ctx, tx, store.GroupRow{
		ID: gid, TenantID: h.cfg.TenantID, Region: h.cfg.Region,
		Name: name, Description: req.Description, Status: "active",
	}); err != nil {
		if isUniqueViolation(err) {
			return 0, nil, nil, conflict("group name already in use")
		}
		return 0, nil, nil, err
	}
	if err := h.recordMutation(ctx, tx, "group.create", outbox.SubjectGroupCreated, "group", gid.String()); err != nil {
		return 0, nil, nil, err
	}
	created, err := h.deps.Store.GetGroup(ctx, tx, gid)
	if err != nil {
		return 0, nil, nil, err
	}
	return http.StatusCreated, groupDTO(created), nil, nil
}

func (h *handler) listGroups(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	limit, offset, perr := pagination(r)
	if perr != nil {
		h.writeErr(w, ctx, perr)
		return
	}
	tx, err := h.begin(ctx)
	if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()

	groups, total, err := h.deps.Store.ListGroups(ctx, tx, limit, offset)
	if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	items := make([]contract.Group, 0, len(groups))
	for _, g := range groups {
		items = append(items, groupDTO(g))
	}
	writeJSON(w, http.StatusOK, contract.ListResponse[contract.Group]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handler) getGroup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, perr := pathUUID(r, "id")
	if perr != nil {
		h.writeErr(w, ctx, perr)
		return
	}
	tx, err := h.begin(ctx)
	if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()

	g, err := h.deps.Store.GetGroup(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		h.writeErr(w, ctx, notFound("group not found"))
		return
	}
	if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	writeJSON(w, http.StatusOK, groupDTO(g))
}

func (h *handler) updateGroup(ctx context.Context, r *http.Request, tx pgx.Tx, body []byte) (int, any, func(context.Context), error) {
	id, perr := pathUUID(r, "id")
	if perr != nil {
		return 0, nil, nil, perr
	}
	var req contract.UpdateGroupRequest
	if err := decodeJSON(body, &req); err != nil {
		return 0, nil, nil, err
	}
	patch := store.GroupPatch{Description: req.Description}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return 0, nil, nil, unprocessable("validation failed",
				FieldError{Pointer: "/name", Detail: "must not be empty"})
		}
		patch.Name = &name
	}
	updated, err := h.deps.Store.UpdateGroup(ctx, tx, id, patch)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, nil, notFound("group not found")
	}
	if err != nil {
		if isUniqueViolation(err) {
			return 0, nil, nil, conflict("group name already in use")
		}
		return 0, nil, nil, err
	}
	if err := h.recordMutation(ctx, tx, "group.update", outbox.SubjectGroupUpdated, "group", id.String()); err != nil {
		return 0, nil, nil, err
	}
	return http.StatusOK, groupDTO(updated), nil, nil
}

func (h *handler) deleteGroup(ctx context.Context, r *http.Request, tx pgx.Tx, _ []byte) (int, any, func(context.Context), error) {
	id, perr := pathUUID(r, "id")
	if perr != nil {
		return 0, nil, nil, perr
	}
	current, err := h.deps.Store.GetGroup(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, nil, notFound("group not found")
	}
	if err != nil {
		return 0, nil, nil, err
	}
	if current.Status == "deleted" {
		return http.StatusOK, groupDTO(current), nil, nil
	}
	deleted := "deleted"
	after, err := h.deps.Store.UpdateGroup(ctx, tx, id, store.GroupPatch{Status: &deleted})
	if err != nil {
		return 0, nil, nil, err
	}
	if err := h.recordMutation(ctx, tx, "group.delete", outbox.SubjectGroupDeleted, "group", id.String()); err != nil {
		return 0, nil, nil, err
	}
	return http.StatusOK, groupDTO(after), nil, nil
}
