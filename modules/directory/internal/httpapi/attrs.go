package httpapi

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/users"
	"github.com/jackc/pgx/v5"
)

// errNoActiveSchema means the tenant has no published attribute schema; a
// metadata write against it is denied (010 §3.5 F4, STRUCTURE rule 7). It is
// the SAME sentinel the shared spine returns, so errors.Is matches across the
// two packages (032ea D-E3).
var errNoActiveSchema = users.ErrNoActiveSchema

// validateAndMerge delegates to the shared spine's single validation authority
// (032ea D-E3) and converts its verdicts into the HTTP field shape. A missing
// schema is a deny-closed error; validation failures come back as field errors
// (the caller maps them to 422).
func (h *handler) validateAndMerge(ctx context.Context, tx pgx.Tx, bag string, existing, input json.RawMessage) (json.RawMessage, []FieldError, error) {
	merged, fieldErrs, err := h.deps.Spine.Merge(ctx, tx, h.cfg.TenantID, bag, existing, input)
	if err != nil {
		return nil, nil, err
	}
	if len(fieldErrs) == 0 {
		return merged, nil, nil
	}
	return nil, toHTTPFields(fieldErrs), nil
}

// toHTTPFields converts the directory contract's field verdicts into the HTTP
// problem shape. The two structs are deliberately identical (032ea §4.1) — this
// is a type change, never a value change.
func toHTTPFields(in []contract.FieldError) []FieldError {
	out := make([]FieldError, 0, len(in))
	for _, f := range in {
		out = append(out, FieldError{Pointer: f.Pointer, Detail: f.Detail})
	}
	return out
}

// mapAttrErr maps validateAndMerge errors to their HTTP problem; a missing
// active schema is a deny-closed 422 (012 §8 Q18) and a body that is not a JSON
// object is a 400 (012 §3.6).
func mapAttrErr(err error) error {
	switch {
	case errors.Is(err, errNoActiveSchema):
		return unprocessable("no active attribute schema is published")
	case errors.Is(err, users.ErrNotJSONObject):
		return badRequest(err.Error())
	default:
		return err
	}
}
