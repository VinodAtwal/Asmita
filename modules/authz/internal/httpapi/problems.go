package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/VinodAtwal/Asmita/libs/idempotency"
	"github.com/VinodAtwal/Asmita/modules/authz/internal/catalog"
)

// Problem is the RFC 9457 application/problem+json error envelope
// (`036a` §3.6, directory `012` §3.6 shape — module-owned copy per D-idem).
type Problem struct {
	Type   string       `json:"type"`
	Title  string       `json:"title"`
	Status int          `json:"status"`
	Detail string       `json:"detail,omitempty"`
	Code   string       `json:"code"`
	Errors []FieldError `json:"errors,omitempty"`
}

// FieldError is a path-tagged validation failure (pointer like "/email").
type FieldError struct {
	Pointer string `json:"pointer"`
	Detail  string `json:"detail"`
}

// Closed error-code set (`012` §3.6).
const (
	codeInvalidRequest = "invalid_request"
	codeNotFound       = "not_found"
	codeConflict       = "conflict"
	codeUnprocessable  = "unprocessable_entity"
	codeKeyReuse       = "idempotency_key_reuse"
	codeInternal       = "internal"
)

// apiError is a handler-returned error carrying the HTTP problem body
// verbatim (validation and path errors); store errors go through mapErr.
type apiError struct {
	status int
	prob   Problem
}

func (e *apiError) Error() string { return e.prob.Detail }

func newProblem(status int, code, detail string, fields ...FieldError) *apiError {
	return &apiError{
		status: status,
		prob: Problem{
			Type:   "about:blank",
			Title:  http.StatusText(status),
			Status: status,
			Detail: detail,
			Code:   code,
			Errors: fields,
		},
	}
}

func badRequest(detail string, fields ...FieldError) *apiError {
	return newProblem(http.StatusBadRequest, codeInvalidRequest, detail, fields...)
}

func notFound(detail string) *apiError {
	return newProblem(http.StatusNotFound, codeNotFound, detail)
}

func unprocessable(detail string, fields ...FieldError) *apiError {
	return newProblem(http.StatusUnprocessableEntity, codeUnprocessable, detail, fields...)
}

// writeJSON marshals a read-response DTO (mutations marshal in the
// idempotent wrapper so the stored bytes are the replayed bytes).
func writeJSON(w http.ResponseWriter, status int, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, codeInternal, "internal error")
		return
	}
	writeRawJSON(w, status, raw)
}

// mapErr converts a store error into (status, code, detail, fields) — U5's
// table. One sentinel ⇒ one status: ErrNotFound/ErrUnknownPermission ⇒ 404,
// ErrConflict/ErrSystemRole ⇒ 409, ErrInvalid ⇒ 422 with its field,
// ErrKeyReuse ⇒ 409 idempotency_key_reuse, anything else ⇒ 500 internal.
// The OpError wrapper (if present) supplies the detail and the field;
// bare sentinels fall back to defaults pinned by U5.
func mapErr(err error) (status int, code string, detail string, fields []FieldError) {
	var op *catalog.OpError
	if errors.As(err, &op) && op.Detail != "" {
		detail = op.Detail
	}
	switch {
	case errors.Is(err, catalog.ErrUnknownPermission), errors.Is(err, catalog.ErrNotFound):
		if detail == "" {
			detail = "not found"
		}
		return http.StatusNotFound, codeNotFound, detail, nil
	case errors.Is(err, catalog.ErrSystemRole):
		if detail == "" {
			detail = "the system role cannot be modified"
		}
		return http.StatusConflict, codeConflict, detail, nil
	case errors.Is(err, catalog.ErrConflict):
		if detail == "" {
			detail = "conflict"
		}
		return http.StatusConflict, codeConflict, detail, nil
	case errors.Is(err, catalog.ErrInvalid):
		if detail == "" {
			detail = "invalid request"
		}
		if op != nil && op.Field != "" {
			fields = []FieldError{{Pointer: "/" + op.Field, Detail: detail}}
		}
		return http.StatusUnprocessableEntity, codeUnprocessable, detail, fields
	case errors.Is(err, idempotency.ErrKeyReuse):
		return http.StatusConflict, codeKeyReuse,
			"Idempotency-Key was already used with a different request body", nil
	default:
		return http.StatusInternalServerError, codeInternal, "internal error", nil
	}
}

func writeProblem(w http.ResponseWriter, status int, code, detail string, fields ...FieldError) {
	writeProblemDoc(w, Problem{
		Type:   "about:blank",
		Title:  http.StatusText(status),
		Status: status,
		Detail: detail,
		Code:   code,
		Errors: fields,
	})
}

func writeProblemDoc(w http.ResponseWriter, p Problem) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

// writeRawJSON writes a non-204 success body (already marshalled — byte
// identity matters for idempotent replay, `012` §3.9.1).
func writeRawJSON(w http.ResponseWriter, status int, raw []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

// writeStored replays or writes a finished response: 204 carries no body
// (a stored nil body replays as a bare 204 — build decision).
func writeStored(w http.ResponseWriter, status int, raw []byte) {
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	writeRawJSON(w, status, raw)
}
