package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (h *handler) createUser(ctx context.Context, r *http.Request, tx pgx.Tx, body []byte) (int, any, func(context.Context), error) {
	var req contract.CreateUserRequest
	if err := decodeJSON(body, &req); err != nil {
		return 0, nil, nil, err
	}
	email := normalizeEmail(req.Email)
	name := strings.TrimSpace(req.Name)
	fields := []FieldError{}
	if !validEmail(email) {
		fields = append(fields, FieldError{Pointer: "/email", Detail: "must be a valid email address"})
	}
	if name == "" {
		fields = append(fields, FieldError{Pointer: "/name", Detail: "must not be empty"})
	}
	if len(fields) > 0 {
		return 0, nil, nil, unprocessable("validation failed", fields...)
	}

	userMeta := json.RawMessage(`{}`)
	if len(req.UserMetadata) > 0 {
		merged, fields, err := h.validateAndMerge(ctx, tx, "user_metadata", nil, req.UserMetadata)
		if err != nil {
			return 0, nil, nil, mapAttrErr(err)
		}
		if len(fields) > 0 {
			return 0, nil, nil, unprocessable("invalid user_metadata", fields...)
		}
		userMeta = merged
	}
	appMeta := json.RawMessage(`{}`)
	if len(req.AppMetadata) > 0 {
		merged, fields, err := h.validateAndMerge(ctx, tx, "app_metadata", nil, req.AppMetadata)
		if err != nil {
			return 0, nil, nil, mapAttrErr(err)
		}
		if len(fields) > 0 {
			return 0, nil, nil, unprocessable("invalid app_metadata", fields...)
		}
		appMeta = merged
	}

	if _, exists, err := h.deps.Store.FindActiveUserByEmail(ctx, tx, email); err != nil {
		return 0, nil, nil, err
	} else if exists {
		return 0, nil, nil, conflict("email already in use")
	}

	rawID, err := ids.New()
	if err != nil {
		return 0, nil, nil, err
	}
	uid, err := uuid.Parse(rawID)
	if err != nil {
		return 0, nil, nil, err
	}
	if err := h.deps.Store.InsertUser(ctx, tx, store.UserRow{
		ID: uid, TenantID: h.cfg.TenantID, Region: h.cfg.Region,
		Email: email, Name: name, Status: "active",
		UserMetadata: userMeta, AppMetadata: appMeta,
	}); err != nil {
		return 0, nil, nil, err
	}
	if req.Username != "" {
		if err := h.deps.Idents.EnsureTx(ctx, tx, h.cfg.TenantID, h.cfg.Region, uid.String(), "username", req.Username, true); err != nil {
			return 0, nil, nil, mapIdentifierErr(err)
		}
	}
	if req.Password != "" {
		if err := h.deps.Creds.SetPasswordTx(ctx, tx, h.cfg.TenantID, h.cfg.Region, uid.String(), []byte(req.Password)); err != nil {
			return 0, nil, nil, mapPasswordErr(err)
		}
	}
	if err := h.recordMutation(ctx, tx, "user.create", outbox.SubjectUserCreated, "user", uid.String()); err != nil {
		return 0, nil, nil, err
	}

	created, err := h.deps.Store.GetUser(ctx, tx, uid)
	if err != nil {
		return 0, nil, nil, err
	}
	return http.StatusCreated, userDTO(created), nil, nil
}

func (h *handler) listUsers(w http.ResponseWriter, r *http.Request) {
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

	users, total, err := h.deps.Store.ListUsers(ctx, tx, limit, offset)
	if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	items := make([]contract.User, 0, len(users))
	for _, u := range users {
		items = append(items, userDTO(u))
	}
	writeJSON(w, http.StatusOK, contract.ListResponse[contract.User]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handler) getUser(w http.ResponseWriter, r *http.Request) {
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

	u, err := h.deps.Store.GetUser(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		h.writeErr(w, ctx, notFound("user not found"))
		return
	}
	if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	writeJSON(w, http.StatusOK, userDTO(u))
}

func (h *handler) updateUser(ctx context.Context, r *http.Request, tx pgx.Tx, body []byte) (int, any, func(context.Context), error) {
	id, perr := pathUUID(r, "id")
	if perr != nil {
		return 0, nil, nil, perr
	}
	var req contract.UpdateUserRequest
	if err := decodeJSON(body, &req); err != nil {
		return 0, nil, nil, err
	}
	if req.Status != nil && *req.Status != "active" && *req.Status != "disabled" {
		return 0, nil, nil, unprocessable("validation failed",
			FieldError{Pointer: "/status", Detail: "must be active or disabled"})
	}

	current, err := h.deps.Store.GetUser(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, nil, notFound("user not found")
	}
	if err != nil {
		return 0, nil, nil, err
	}

	patch := store.UserPatch{Name: req.Name, Status: req.Status}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return 0, nil, nil, unprocessable("validation failed",
				FieldError{Pointer: "/name", Detail: "must not be empty"})
		}
		patch.Name = &name
	}
	if req.Email != nil {
		email := normalizeEmail(*req.Email)
		if !validEmail(email) {
			return 0, nil, nil, unprocessable("validation failed",
				FieldError{Pointer: "/email", Detail: "must be a valid email address"})
		}
		if email != current.Email {
			if _, exists, err := h.deps.Store.FindActiveUserByEmail(ctx, tx, email); err != nil {
				return 0, nil, nil, err
			} else if exists {
				return 0, nil, nil, conflict("email already in use")
			}
		}
		patch.Email = &email
	}
	if req.UserMetadata != nil {
		merged, fields, err := h.validateAndMerge(ctx, tx, "user_metadata", current.UserMetadata, *req.UserMetadata)
		if err != nil {
			return 0, nil, nil, mapAttrErr(err)
		}
		if len(fields) > 0 {
			return 0, nil, nil, unprocessable("invalid user_metadata", fields...)
		}
		patch.UserMetadata = &merged
	}
	if req.AppMetadata != nil {
		merged, fields, err := h.validateAndMerge(ctx, tx, "app_metadata", current.AppMetadata, *req.AppMetadata)
		if err != nil {
			return 0, nil, nil, mapAttrErr(err)
		}
		if len(fields) > 0 {
			return 0, nil, nil, unprocessable("invalid app_metadata", fields...)
		}
		patch.AppMetadata = &merged
	}

	updated, err := h.deps.Store.UpdateUser(ctx, tx, id, patch)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, nil, notFound("user not found")
	}
	if err != nil {
		return 0, nil, nil, err
	}
	subject := outbox.SubjectUserUpdated
	if req.Status != nil {
		subject = outbox.SubjectUserStatus
	}
	if err := h.recordMutation(ctx, tx, "user.update", subject, "user", id.String()); err != nil {
		return 0, nil, nil, err
	}
	return http.StatusOK, userDTO(updated), nil, nil
}

func (h *handler) deleteUser(ctx context.Context, r *http.Request, tx pgx.Tx, _ []byte) (int, any, func(context.Context), error) {
	id, perr := pathUUID(r, "id")
	if perr != nil {
		return 0, nil, nil, perr
	}
	current, err := h.deps.Store.GetUser(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, nil, notFound("user not found")
	}
	if err != nil {
		return 0, nil, nil, err
	}
	if current.Status == "deleted" {
		return http.StatusOK, userDTO(current), nil, nil
	}
	deleted := "deleted"
	updated, err := h.deps.Store.UpdateUser(ctx, tx, id, store.UserPatch{Status: &deleted})
	if err != nil {
		return 0, nil, nil, err
	}
	if err := h.recordMutation(ctx, tx, "user.delete", outbox.SubjectUserDeleted, "user", id.String()); err != nil {
		return 0, nil, nil, err
	}
	return http.StatusOK, userDTO(updated), nil, nil
}
