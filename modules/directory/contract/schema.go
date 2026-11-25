package contract

import (
	"context"
	"encoding/json"
	"errors"
)

// ErrNoActiveSchema means the tenant has no published attribute schema. It is
// a CONFIGURATION state, not a fault — the admin API already reports it as a
// 422 ("no active attribute schema is published") rather than a 500 — and it
// is the ONE error a Fields caller may translate into an empty list
// (032ea §8 Q14 = A): "nothing is configured yet" is exactly the
// "nothing to collect" case, whereas every other error stays fatal. It lives
// in contract so a consumer outside internal/users can tell the two apart
// without guessing.
var ErrNoActiveSchema = errors.New("directory: no active attribute schema")

// FieldDescriptor is the RENDERING projection of one compiled attribute. The
// compiled schema (internal/attributeschema.Schema, whose Rules embed
// *regexp.Regexp) never crosses this boundary, and neither does the spec
// document — M1.3 keeps both inside the directory (D-E2). PatternText is a
// display hint ONLY: enforcement is Validate's job, never the caller's.
type FieldDescriptor struct {
	Name        string          `json:"name"`
	Bag         string          `json:"bag"`  // "user_metadata" | "app_metadata"
	Kind        string          `json:"kind"` // attributeschema.Kind.String()
	Required    bool            `json:"required"`
	Sensitive   bool            `json:"sensitive"`
	WritableBy  string          `json:"writable_by"` // "admin" | "self" | "none"
	ReadableBy  string          `json:"readable_by"`
	DisplayName string          `json:"display_name"`
	Description string          `json:"description,omitempty"`
	ReadOnly    bool            `json:"read_only"` // WritableBy != "self" (admin|none, §8 Q1)
	Enum        []string        `json:"enum,omitempty"`
	MinLength   int             `json:"min_length,omitempty"`
	MaxLength   int             `json:"max_length,omitempty"`
	PatternText string          `json:"pattern,omitempty"`
	MinNumber   string          `json:"min_number,omitempty"`
	MaxNumber   string          `json:"max_number,omitempty"`
	MinDate     string          `json:"min_date,omitempty"`
	MaxDate     string          `json:"max_date,omitempty"`
	MaxItems    int             `json:"max_items,omitempty"`
	Default     json.RawMessage `json:"default,omitempty"`
}

// FieldError is one per-field rejection. It is byte-compatible with the
// directory's existing HTTP shape (internal/httpapi FieldError{Pointer,Detail})
// so a form summary built from either renders identically.
type FieldError struct {
	Pointer string `json:"pointer"` // JSON-Pointer to the field, "/given_name"
	Detail  string `json:"detail"`  // human-readable, never echoes the value
}

// FieldErrors is a whole-write rejection carrying its per-field verdicts. It
// travels as an `error` so a create seam can keep a two-value signature while
// still telling the caller WHICH fields failed (032ea §5 steps 1-2, §6.3's
// "FieldError(s) ⇒ 422 + FormSummary"). Use errors.As to recover it; any other
// error is infrastructure and must be treated deny-closed.
type FieldErrors []FieldError

func (f FieldErrors) Error() string {
	if len(f) == 0 {
		return "directory: validation failed"
	}
	return "directory: " + f[0].Pointer + ": " + f[0].Detail
}

// AttributeSchema is the M1.3 schema's cross-module surface: what a form may
// render, and the single authority that decides what a submission accepts.
type AttributeSchema interface {
	// Fields returns the tenant's active schema projected for rendering, in
	// declaration order (Keycloak guiOrder precedence).
	//
	// PROJECTION RULE (§8 Q1, answered A 2026-11-11) — one rule, computed
	// here, derived from the schema's own two axes; a caller never re-derives
	// it:
	//
	//	readable_by=self   && writable_by=self            => EDITABLE
	//	readable_by=self   && writable_by=admin | none    => READONLY
	//	                                    (rendered, disabled,
	//	                                     hint "Managed by your administrator")
	//	readable_by=admin | none  (any writable_by)       => HIDDEN
	//	                                    (NOT returned at all)
	//
	// Both axes are always concrete by the time they reach here: writable_by
	// defaults to admin and readable_by defaults to writable_by
	// (attributeschema/compile.go:136-148, normalized at :175), so a schema
	// that says nothing renders nothing to self-service — deny-closed by
	// default.
	//
	// Deny-closed: an unreadable spec or a compile failure returns an error —
	// NEVER an empty slice, so a caller can never mistake "broken" for
	// "nothing to collect" (which would skip A7 incorrectly). The ONE
	// exception is ErrNoActiveSchema (032ea §8 Q14 = A): "no version is
	// published" is an *unconfigured* state, not a fault, and is exactly what
	// internal/httpapi already reports as 422 rather than 500 — callers map
	// it to an empty list and every other error stays fatal. An empty result
	// on a SUCCESS means "the schema genuinely has nothing a user may see",
	// which is a different fact and is what makes A7 skip.
	Fields(ctx context.Context, tenantID string) ([]FieldDescriptor, error)

	// Validate applies the tenant's active schema server-side and returns the
	// accepted bag plus per-field rule errors. This is THE ONLY VALIDATION
	// AUTHORITY for attribute input (M1.3, D-E2).
	//
	// It LOADS the subject's current bag itself (directory-owned data, read
	// under the caller's tenant context) so no caller ever has to fetch
	// `user_metadata` to validate against it — there was no such reader in
	// the repo before this design, and inventing one per caller would push
	// the merge rule to N sites. requiredness is enforced on the MERGED
	// result, so a user cannot drop a required attribute (index O5).
	//
	// accepted is the merged result the caller must persist. fieldErrs is
	// empty on success. An error is infrastructure — deny-closed: the caller
	// must reject the submission, never fall back to accepting it. input
	// values are never echoed in fieldErrs.
	Validate(ctx context.Context, tenantID, subject, bag string,
		input map[string]json.RawMessage) (accepted map[string]json.RawMessage, fieldErrs []FieldError, err error)
}
