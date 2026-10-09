package httpapi

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/VinodAtwal/Asmita/modules/directory/internal/attributeschema"
	"github.com/jackc/pgx/v5"
)

// errNoActiveSchema means the tenant has no published attribute schema; a
// metadata write against it is denied (010 §3.5 F4, STRUCTURE rule 7).
var errNoActiveSchema = errors.New("no active attribute schema")

// validateAndMerge compiles the tenant's active schema and validates the
// incoming bag against it, returning the merged bag to persist (012 §3.7/§3.8).
// A missing schema is a deny-closed error; validation failures are returned as
// field errors (the caller maps them to 422).
func (h *handler) validateAndMerge(ctx context.Context, tx pgx.Tx, bag string, existing, input json.RawMessage) (json.RawMessage, []FieldError, error) {
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	if len(existing) == 0 {
		existing = json.RawMessage(`{}`)
	}
	ver, ok, err := h.deps.Schema.GetActiveTx(ctx, tx, h.cfg.TenantID)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, errNoActiveSchema
	}
	schema, _, err := attributeschema.Compile(ver.Spec, h.deps.Log)
	if err != nil {
		return nil, nil, err
	}
	existingMap := map[string]json.RawMessage{}
	if err := json.Unmarshal(existing, &existingMap); err != nil {
		return nil, nil, badRequest("existing metadata is not a JSON object")
	}
	inputMap := map[string]json.RawMessage{}
	if err := json.Unmarshal(input, &inputMap); err != nil {
		return nil, nil, badRequest(bag + " is not a JSON object")
	}
	merged, errs := schema.ValidateBag(bag, existingMap, inputMap)
	if len(errs) > 0 {
		return nil, fieldErrors(errs), nil
	}
	raw, err := json.Marshal(merged)
	if err != nil {
		return nil, nil, err
	}
	return raw, nil, nil
}

func attrPointer(err error) string {
	var ae *attributeschema.Error
	if errors.As(err, &ae) && ae.Attr != "" {
		return "/" + ae.Attr
	}
	return ""
}

// fieldErrors maps attribute validation failures to path-tagged field errors
// (012 §3.8: pointer "/"+attr, bag-wide failures carry an empty pointer).
func fieldErrors(errs []error) []FieldError {
	out := make([]FieldError, 0, len(errs))
	for _, e := range errs {
		out = append(out, FieldError{Pointer: attrPointer(e), Detail: e.Error()})
	}
	return out
}

// mapAttrErr maps validateAndMerge errors to their HTTP problem; a missing
// active schema is a deny-closed 422 (012 §8 Q18).
func mapAttrErr(err error) error {
	if errors.Is(err, errNoActiveSchema) {
		return unprocessable("no active attribute schema is published")
	}
	return err
}
