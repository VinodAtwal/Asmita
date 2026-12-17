package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/store"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/users"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (h *handler) createUser(ctx context.Context, r *http.Request, tx pgx.Tx, body []byte) (int, any, func(context.Context), error) {
	var req contract.CreateUserRequest
	if err := decodeJSON(body, &req); err != nil {
		return 0, nil, nil, err
	}
	subject, err := h.deps.Spine.CreateAdminTx(ctx, tx, h.cfg.TenantID, h.cfg.Region, users.CreateArgs{
		Email:        req.Email,
		Name:         req.Name,
		Username:     req.Username,
		Password:     req.Password,
		UserMetadata: req.UserMetadata,
		Actor:        "admin",
	}, req.AppMetadata)
	if err != nil {
		return 0, nil, nil, mapCreateErr(err)
	}
	uid, err := uuid.Parse(subject)
	if err != nil {
		return 0, nil, nil, err
	}
	created, err := h.deps.Store.GetUser(ctx, tx, uid)
	if err != nil {
		return 0, nil, nil, err
	}
	proj, err := h.adminProjection(ctx, tx)
	if err != nil {
		return 0, nil, nil, err
	}
	rendered, post := h.renderUserDeferred(proj, created)
	return http.StatusCreated, rendered, post, nil
}

// mapCreateErr turns a spine failure into its HTTP problem: per-field verdicts
// to 422, a duplicate email to 409, identifier sentinels through the existing
// vocabulary, everything else deny-closed to 500 (032ea §5 mapping table).
func mapCreateErr(err error) error {
	var fe contract.FieldErrors
	if errors.As(err, &fe) {
		return unprocessable("validation failed", toHTTPFields(fe)...)
	}
	if errors.Is(err, contract.ErrEmailTaken) {
		return conflict("email already in use")
	}
	return mapAttrErr(mapIdentifierErr(err))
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
	proj, err := h.adminProjection(ctx, tx)
	if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	for _, u := range users {
		items = append(items, h.renderUser(ctx, proj, u))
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
	proj, err := h.adminProjection(ctx, tx)
	if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	writeJSON(w, http.StatusOK, h.renderUser(ctx, proj, u))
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
		email := users.NormalizeEmail(*req.Email)
		if !users.ValidEmail(email) {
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
	proj, err := h.adminProjection(ctx, tx)
	if err != nil {
		return 0, nil, nil, err
	}
	rendered, post := h.renderUserDeferred(proj, updated)
	return http.StatusOK, rendered, post, nil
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
		proj, err := h.adminProjection(ctx, tx)
		if err != nil {
			return 0, nil, nil, err
		}
		body, post := h.renderUserDeferred(proj, current)
		return http.StatusOK, body, post, nil
	}
	deleted := "deleted"
	updated, err := h.deps.Store.UpdateUser(ctx, tx, id, store.UserPatch{Status: &deleted})
	if err != nil {
		return 0, nil, nil, err
	}
	if err := h.recordMutation(ctx, tx, "user.delete", outbox.SubjectUserDeleted, "user", id.String()); err != nil {
		return 0, nil, nil, err
	}
	proj, err := h.adminProjection(ctx, tx)
	if err != nil {
		return 0, nil, nil, err
	}
	body, post := h.renderUserDeferred(proj, updated)
	return http.StatusOK, body, post, nil
}
