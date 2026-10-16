package httpapi

import (
	"context"
	"net/http"
	"strconv"

	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/attributeschema"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/outbox"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
	"github.com/jackc/pgx/v5"
)

func (h *handler) publishSchema(ctx context.Context, _ *http.Request, tx pgx.Tx, body []byte) (int, any, func(context.Context), error) {
	var req contract.PublishSchemaRequest
	if err := decodeJSON(body, &req); err != nil {
		return 0, nil, nil, err
	}
	if len(req.Spec) == 0 {
		return 0, nil, nil, unprocessable("validation failed", FieldError{Pointer: "/spec", Detail: "is required"})
	}
	// Compile-or-fail off the write path: a bad spec never opens a transaction.
	// The compiled hash is handed to PublishVersionTx so the spec is compiled
	// exactly once per publish.
	_, compiledHash, err := attributeschema.Compile(req.Spec, h.deps.Log)
	if err != nil {
		return 0, nil, nil, unprocessable("invalid attribute schema", FieldError{Pointer: "/spec", Detail: err.Error()})
	}
	row, err := h.deps.Schema.PublishVersionTx(ctx, tx, h.cfg.TenantID, h.cfg.Region, req.Spec, compiledHash)
	if err != nil {
		if isUniqueViolation(err) {
			return 0, nil, nil, conflict("attribute schema publish raced another publish; retry")
		}
		return 0, nil, nil, err
	}
	if err := h.recordMutation(ctx, tx, "attribute_schema.publish", outbox.SubjectAttributeSchemaPublished, "attribute_schema", row.ID.String()); err != nil {
		return 0, nil, nil, err
	}
	return http.StatusCreated, schemaVersionDTO(row.Version, row.Spec, row.SpecHash, row.CreatedAt), nil, nil
}

func (h *handler) listSchema(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	limit, offset, perr := pagination(r)
	if perr != nil {
		h.writeErr(w, ctx, perr)
		return
	}
	// ListVersions returns the full (unbounded) version set; page it in memory
	// so the envelope matches the store-backed lists (requested limit/offset +
	// true total). Versions grow without bound, so the cap matters.
	versions, err := h.deps.Schema.ListVersions(ctx, h.cfg.TenantID)
	if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	total := len(versions)
	start := offset
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}
	items := make([]contract.AttributeSchemaVersion, 0, end-start)
	for _, v := range versions[start:end] {
		items = append(items, schemaVersionDTO(v.Version, v.Spec, v.SpecHash, v.CreatedAt))
	}
	writeJSON(w, http.StatusOK, contract.ListResponse[contract.AttributeSchemaVersion]{
		Items: items, Total: total, Limit: limit, Offset: offset,
	})
}

func (h *handler) getSchema(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	raw := gwycontract.PathVar(r, "version")
	version, err := strconv.Atoi(raw)
	if err != nil || version < 1 {
		h.writeErr(w, ctx, badRequest("invalid version"))
		return
	}
	row, err := h.deps.Schema.GetVersion(ctx, h.cfg.TenantID, version)
	if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	if row == nil {
		h.writeErr(w, ctx, notFound("attribute schema version not found"))
		return
	}
	writeJSON(w, http.StatusOK, schemaVersionDTO(row.Version, row.Spec, row.SpecHash, row.CreatedAt))
}
