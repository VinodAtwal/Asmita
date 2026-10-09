package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// Problem is the RFC 9457 application/problem+json error envelope (012 §3.6).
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

// Closed error-code set (012 §3.6).
const (
	codeInvalidRequest = "invalid_request"
	codeNotFound       = "not_found"
	codeConflict       = "conflict"
	codeUnprocessable  = "unprocessable_entity"
	codeKeyReuse       = "idempotency_key_reuse"
	codeInternal       = "internal"
)

// apiError is a handler-returned error carrying the HTTP problem to emit.
type apiError struct {
	status int
	code   string
	detail string
	fields []FieldError
}

func (e *apiError) Error() string { return e.code + ": " + e.detail }

func newProblem(status int, code, detail string, fields ...FieldError) *apiError {
	return &apiError{status: status, code: code, detail: detail, fields: fields}
}

func badRequest(detail string) *apiError {
	return newProblem(http.StatusBadRequest, codeInvalidRequest, detail)
}

func notFound(detail string) *apiError {
	return newProblem(http.StatusNotFound, codeNotFound, detail)
}

func conflict(detail string) *apiError {
	return newProblem(http.StatusConflict, codeConflict, detail)
}

func unprocessable(detail string, fields ...FieldError) *apiError {
	return newProblem(http.StatusUnprocessableEntity, codeUnprocessable, detail, fields...)
}

// writeProblem writes an RFC 9457 problem document. It is the only 4xx/5xx
// writer for the 500 fallback path (handlers return *apiError instead).
func writeProblem(w http.ResponseWriter, status int, code, detail string, fields ...FieldError) {
	writeProblemDoc(w, Problem{
		Type: "about:blank", Title: http.StatusText(status), Status: status,
		Detail: detail, Code: code, Errors: fields,
	})
}

func writeProblemDoc(w http.ResponseWriter, p Problem) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

// writeErr maps a handler error to a response: a known *apiError renders its
// problem; anything else is logged (corr/op) and rendered as an opaque 500.
func (h *handler) writeErr(w http.ResponseWriter, ctx context.Context, err error) {
	var ae *apiError
	if errors.As(err, &ae) {
		writeProblemDoc(w, Problem{
			Type: "about:blank", Title: http.StatusText(ae.status), Status: ae.status,
			Detail: ae.detail, Code: ae.code, Errors: ae.fields,
		})
		return
	}
	h.serverError(w, ctx, err)
}

// serverError logs the real error with the gateway trace ids and returns an
// opaque 500 (never leaks DB detail — 012 §3.6).
func (h *handler) serverError(w http.ResponseWriter, ctx context.Context, err error) {
	h.deps.Log.Error("directory admin: internal error",
		"err", err,
		"corr_id", gwycontract.RequestID(ctx),
		"op_id", gwycontract.OpID(ctx))
	writeProblem(w, http.StatusInternalServerError, codeInternal, "internal error")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeRawJSON(w http.ResponseWriter, status int, raw []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}
