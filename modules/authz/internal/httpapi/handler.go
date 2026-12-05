package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/idempotency"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authz/internal/catalog"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// Config identifies the tenant every route serves (from AdminConfig).
type Config struct {
	TenantID string
	Region   string
}

// Deps are the httpapi's injected dependencies. Store already carries the
// pool/audit/log trio; Idem is the claim/replay store for mutations.
type Deps struct {
	Pool       *pgxpool.Pool
	Store      *catalog.Store
	Idem       *idempotency.Store
	Log        *slog.Logger
	Principals directorycontract.PrincipalReader
}

// maxBodyBytes matches directory `idempotency.go` verbatim (`036a` §3.6).
const maxBodyBytes = 1 << 20

type handler struct {
	cfg  Config
	deps Deps
}

func newHandler(cfg Config, deps Deps) *handler {
	return &handler{cfg: cfg, deps: deps}
}

func (h *handler) tenant() tenancy.Tenant {
	return tenancy.Tenant{ID: h.cfg.TenantID, Region: h.cfg.Region}
}

// begin opens the tenant-scoped mutation tx (directory `support.go`
// `h.begin` shape: RLS GUCs from config, never from request input — C4).
func (h *handler) begin(ctx context.Context) (pgx.Tx, error) {
	return tenancy.Begin(ctx, h.deps.Pool, h.tenant())
}

// handlerFunc is a mutation core: it runs on the claim tx and returns the
// status + DTO (nil for 204) or an error for mapErr/apiError to render.
type handlerFunc func(ctx context.Context, r *http.Request, tx pgx.Tx, body []byte) (int, any, error)

// idempotent wraps a mutation with the `012` §3.5 idempotency contract:
// missing key ⇒ 400; claim in the SAME tx as the write; a replay returns
// the stored status+body byte-identically; a non-2xx replay of an earlier
// 4xx (claim rolled back, so no row exists) never happens — a replay row
// only exists for committed 2xx. 204 finishes with a nil body and replays
// as a bare 204 (build decision).
func (h *handler) idempotent(surface string, next handlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			writeProblem(w, http.StatusBadRequest, codeInvalidRequest,
				"Idempotency-Key header is required")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
		if err != nil {
			writeProblem(w, http.StatusBadRequest, codeInvalidRequest,
				"request body is unreadable or too large")
			return
		}
		hash := idempotency.RequestHash(r.Method, r.URL.Path, body)

		tx, err := h.begin(ctx)
		if err != nil {
			h.serverError(w, ctx, err)
			return
		}
		defer func() { _ = tx.Rollback(ctx) }()

		replay, claimed, err := h.deps.Idem.Claim(ctx, tx, h.cfg.TenantID, h.cfg.Region,
			surface, key, hash)
		switch {
		case errors.Is(err, idempotency.ErrKeyReuse):
			writeProblem(w, http.StatusConflict, codeKeyReuse,
				"Idempotency-Key was already used with a different request body")
			return
		case err != nil:
			h.serverError(w, ctx, err)
			return
		}
		if !claimed {
			if replay.Status < 200 || replay.Status >= 300 {
				h.serverError(w, ctx, errors.New("cached idempotency response is not 2xx"))
				return
			}
			_ = tx.Rollback(ctx)
			writeStored(w, replay.Status, replay.Body)
			return
		}

		status, value, err := next(ctx, r, tx, body)
		if err != nil {
			h.writeErr(w, ctx, err) // deferred rollback discards the claim
			return
		}
		var raw []byte
		if status != http.StatusNoContent {
			if raw, err = json.Marshal(value); err != nil {
				h.serverError(w, ctx, err)
				return
			}
		}
		if err := h.deps.Idem.Finish(ctx, tx, h.cfg.TenantID, surface, key, status, raw); err != nil {
			h.serverError(w, ctx, err)
			return
		}
		if err := tx.Commit(ctx); err != nil {
			h.serverError(w, ctx, err)
			return
		}
		writeStored(w, status, raw)
	})
}

// writeErr renders an error as a problem: handler-built apiErrors pass
// through verbatim, store errors go through mapErr (U5), anything else is
// a logged 500.
func (h *handler) writeErr(w http.ResponseWriter, ctx context.Context, err error) {
	var ae *apiError
	if errors.As(err, &ae) {
		writeProblemDoc(w, ae.prob)
		return
	}
	status, code, detail, fields := mapErr(err)
	if status >= 500 {
		h.deps.Log.Error("authz admin: internal error",
			"request_id", gwycontract.RequestID(ctx), "err", err)
	}
	writeProblem(w, status, code, detail, fields...)
}

func (h *handler) serverError(w http.ResponseWriter, ctx context.Context, err error) {
	h.deps.Log.Error("authz admin: internal error",
		"request_id", gwycontract.RequestID(ctx), "err", err)
	writeProblem(w, http.StatusInternalServerError, codeInternal, "internal error")
}

// decodeJSON rejects an empty body and malformed JSON with a 400 (directory
// `support.go` verbatim messages).
func decodeJSON(body []byte, v any) *apiError {
	if len(bytes.TrimSpace(body)) == 0 {
		return badRequest("request body is required")
	}
	if err := json.Unmarshal(body, v); err != nil {
		return badRequest("invalid JSON body")
	}
	return nil
}

// pagination reads limit/offset query params (default 50/0, limit capped
// 200) — directory `support.go:40-60` verbatim, messages included.
func pagination(r *http.Request) (limit, offset int, ae *apiError) {
	limit, offset = 50, 0
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return 0, 0, badRequest("limit must be a positive integer")
		}
		if n > 200 {
			n = 200
		}
		limit = n
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return 0, 0, badRequest("offset must be a non-negative integer")
		}
		offset = n
	}
	return limit, offset, nil
}

// parseListQuery validates q (≤ 256 — bounds the LIKE pattern) and the
// paging params (U8).
func parseListQuery(r *http.Request) (catalog.ListQuery, *apiError) {
	q := r.URL.Query().Get("q")
	if len(q) > 256 {
		return catalog.ListQuery{}, badRequest("q must be at most 256 characters")
	}
	limit, offset, ae := pagination(r)
	if ae != nil {
		return catalog.ListQuery{}, ae
	}
	return catalog.ListQuery{Search: q, Limit: limit, Offset: offset}, nil
}

// pathUUID parses a path-segment uuid; malformed ⇒ 400 "invalid <name>"
// (body-field uuids are 422 — §3.6 edge table).
func pathUUID(r *http.Request, name string) (uuid.UUID, *apiError) {
	s := gwycontract.PathVar(r, name)
	u, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, badRequest("invalid " + name)
	}
	return u, nil
}

// ---------- response DTOs (U4 golden shapes, §3.6) ----------

type roleJSON struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Description     string    `json:"description"`
	IsSystem        bool      `json:"is_system"`
	PermissionCount int64     `json:"permission_count"`
	UserCount       int64     `json:"user_count"`
	GroupCount      int64     `json:"group_count"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func roleToJSON(r catalog.Role) roleJSON {
	return roleJSON{
		ID: r.ID, Name: r.Name, Description: r.Description, IsSystem: r.IsSystem,
		PermissionCount: r.PermissionCount, UserCount: r.UserCount, GroupCount: r.GroupCount,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

type roleResponse struct {
	Role roleJSON `json:"role"`
}

type rolesListResponse struct {
	Roles         []roleJSON `json:"roles"`
	Total         int64      `json:"total"`
	PolicyVersion int64      `json:"policy_version"`
}

// assignmentJSON is the display-resolved assignment: Name/Missing come from
// the §3.8 seam at read time (the store only knows ids).
type assignmentJSON struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Missing bool   `json:"missing"`
}

// permissionRef is the 3-field permission shape inside a role detail (§3.6:
// detail carries no is_system/bound_to).
type permissionRef struct {
	Name        string `json:"name"`
	Resource    string `json:"resource"`
	Description string `json:"description"`
}

type roleDetailResponse struct {
	Role          roleJSON         `json:"role"`
	PolicyVersion int64            `json:"policy_version"`
	Permissions   []permissionRef  `json:"permissions"`
	Users         []assignmentJSON `json:"users"`
	Groups        []assignmentJSON `json:"groups"`
}

// permissionRow is the 5-field permission shape in the catalog list (§3.6).
type permissionRow struct {
	Name        string `json:"name"`
	Resource    string `json:"resource"`
	Description string `json:"description"`
	IsSystem    bool   `json:"is_system"`
	BoundTo     int64  `json:"bound_to"`
}

type permissionsListResponse struct {
	Permissions   []permissionRow `json:"permissions"`
	Total         int64           `json:"total"`
	PolicyVersion int64           `json:"policy_version"`
}

// createRoleRequest is the POST /admin/v1/roles body.
type createRoleRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
}

// nameRequest is the grant-permission body.
type nameRequest struct {
	Name string `json:"name"`
}

// principalRequest is the assign-user body; assignGroup uses
// assignGroupRequest (distinct field per route — no shared wildcard struct).
type assignUserRequest struct {
	UserID string `json:"user_id"`
}

type assignGroupRequest struct {
	GroupID string `json:"group_id"`
}
