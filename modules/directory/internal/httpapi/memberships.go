package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (h *handler) addMember(ctx context.Context, r *http.Request, tx pgx.Tx, body []byte) (int, any, func(context.Context), error) {
	groupID, perr := pathUUID(r, "id")
	if perr != nil {
		return 0, nil, nil, perr
	}
	var req contract.AddMemberRequest
	if err := decodeJSON(body, &req); err != nil {
		return 0, nil, nil, err
	}
	userID, perr := parseUUIDValue("user_id", req.UserID)
	if perr != nil {
		return 0, nil, nil, perr
	}

	if _, err := h.deps.Store.GetGroup(ctx, tx, groupID); errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, nil, notFound("group not found")
	} else if err != nil {
		return 0, nil, nil, err
	}
	if _, err := h.deps.Store.GetUser(ctx, tx, userID); errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, nil, notFound("user not found")
	} else if err != nil {
		return 0, nil, nil, err
	}

	_, created, err := h.deps.Store.InsertMembership(ctx, tx, h.cfg.TenantID, h.cfg.Region, userID, groupID)
	if err != nil {
		return 0, nil, nil, err
	}
	resp := contract.Membership{UserID: userID.String(), GroupID: groupID.String(), Status: "active"}
	if !created {
		return http.StatusOK, resp, nil, nil
	}
	if err := h.recordMutation(ctx, tx, "membership.add", outbox.SubjectMembershipAdded, "membership", groupID.String()+":"+userID.String()); err != nil {
		return 0, nil, nil, err
	}
	return http.StatusCreated, resp, nil, nil
}

func (h *handler) listMembers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	groupID, perr := pathUUID(r, "id")
	if perr != nil {
		h.writeErr(w, ctx, perr)
		return
	}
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

	if _, err := h.deps.Store.GetGroup(ctx, tx, groupID); errors.Is(err, pgx.ErrNoRows) {
		h.writeErr(w, ctx, notFound("group not found"))
		return
	} else if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	users, total, err := h.deps.Store.ListMembers(ctx, tx, groupID, limit, offset)
	if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	items := make([]contract.Membership, 0, len(users))
	for _, u := range users {
		items = append(items, contract.Membership{UserID: u.String(), GroupID: groupID.String(), Status: "active"})
	}
	writeJSON(w, http.StatusOK, contract.ListResponse[contract.Membership]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handler) revokeMember(ctx context.Context, r *http.Request, tx pgx.Tx, _ []byte) (int, any, func(context.Context), error) {
	groupID, perr := pathUUID(r, "id")
	if perr != nil {
		return 0, nil, nil, perr
	}
	userID, perr := pathUUID(r, "userID")
	if perr != nil {
		return 0, nil, nil, perr
	}
	changed, err := h.deps.Store.RevokeMembership(ctx, tx, userID, groupID)
	if err != nil {
		return 0, nil, nil, err
	}
	if changed {
		if err := h.recordMutation(ctx, tx, "membership.revoke", outbox.SubjectMembershipRevoked, "membership", groupID.String()+":"+userID.String()); err != nil {
			return 0, nil, nil, err
		}
	}
	return http.StatusOK, contract.Membership{UserID: userID.String(), GroupID: groupID.String(), Status: "revoked"}, nil, nil
}

func parseUUIDValue(field, raw string) (uuid.UUID, *apiError) {
	if raw == "" {
		return uuid.Nil, unprocessable("validation failed", FieldError{Pointer: "/" + field, Detail: "is required"})
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, unprocessable("validation failed", FieldError{Pointer: "/" + field, Detail: "must be a UUID"})
	}
	return id, nil
}
