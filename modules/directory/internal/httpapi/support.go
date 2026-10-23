package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	"github.com/VinodAtwal/Asmita/libs/ids"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/identifiers"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/passwordpolicy"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/store"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	defaultLimit = 50
	maxLimit     = 200
)

// decodeJSON unmarshals a required request body (400 on empty/invalid).
func decodeJSON(body []byte, v any) *apiError {
	if len(bytes.TrimSpace(body)) == 0 {
		return badRequest("request body is required")
	}
	if err := json.Unmarshal(body, v); err != nil {
		return badRequest("invalid JSON body")
	}
	return nil
}

// pagination reads limit/offset query params (default 50/0, limit capped 200).
func pagination(r *http.Request) (int, int, *apiError) {
	limit, offset := defaultLimit, 0
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return 0, 0, badRequest("limit must be a positive integer")
		}
		if n > maxLimit {
			n = maxLimit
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

// normalizeEmail trims and lower-cases the canonical contact.
func normalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// pathUUID parses a UUID path parameter (400 when malformed).
func pathUUID(r *http.Request, name string) (uuid.UUID, *apiError) {
	id, err := uuid.Parse(gwycontract.PathVar(r, name))
	if err != nil {
		return uuid.Nil, badRequest("invalid " + name)
	}
	return id, nil
}

// validEmail reports whether s is a bare RFC 5322 address (no display name).
func validEmail(s string) bool {
	if s == "" {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s
}

// recordMutation writes, on the caller's tenant_app tx: (1) a directory.outbox
// event row and (2) the append-only audit_log row, sharing event_id (013 §3.5).
// Both commit or roll back with the business write (STRUCTURE rule 3). Subject
// is the iam.v1.* catalog constant; payload is metadata-only (no PII values).
func (h *handler) recordMutation(ctx context.Context, tx pgx.Tx, action, subject, resourceType, resourceID string) error {
	eventID, err := ids.New()
	if err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]string{
		"action":        action,
		"resource_type": resourceType,
		"resource_id":   resourceID,
	})
	if err != nil {
		return err
	}
	if err := h.deps.Outbox.Append(ctx, tx, evbus.Event{
		ID:       eventID,
		Type:     subject,
		Source:   outbox.Source,
		CorrID:   gwycontract.RequestID(ctx),
		OpID:     gwycontract.OpID(ctx),
		TenantID: h.cfg.TenantID,
		Region:   h.cfg.Region,
		Payload:  payload,
	}); err != nil {
		return err
	}
	return h.deps.Audit.RecordAudit(ctx, tx, auditcontract.Entry{
		EventID:  eventID,
		Entity:   resourceID,
		Action:   action,
		Actor:    "admin",
		CorrID:   gwycontract.RequestID(ctx),
		OpID:     gwycontract.OpID(ctx),
		TenantID: h.cfg.TenantID,
		Region:   h.cfg.Region,
		Payload:  payload,
	})
}

// mapIdentifierErr maps identifier-store errors to the HTTP problem (409 taken,
// 422 invalid value).
func mapIdentifierErr(err error) error {
	switch {
	case errors.Is(err, identifiers.ErrIdentifierTaken), errors.Is(err, identifiers.ErrUsernameAlreadySet):
		return conflict("identifier is already in use")
	case errors.Is(err, identifiers.ErrInvalidIdentifier):
		return unprocessable("invalid identifier")
	case errors.Is(err, identifiers.ErrUsernameAtSign):
		return unprocessable("username may not contain @ — @ is reserved for email addresses")
	default:
		return err
	}
}

// mapPasswordErr maps the three password-policy validation failures to 422
// (carrying the specific rule that failed). Every other credential-store error
// — a missing tenants row (credentials.ErrNoTenant), a malformed policy
// document (credentials.ErrInvalidPolicy), a hasher or DB failure — is a server
// fault and falls through to the opaque 500 (writeErr/serverError).
func mapPasswordErr(err error) error {
	switch {
	case errors.Is(err, passwordpolicy.ErrTooShort),
		errors.Is(err, passwordpolicy.ErrTooLong),
		errors.Is(err, passwordpolicy.ErrOnDenyList):
		return unprocessable(err.Error())
	default:
		return err
	}
}

func userDTO(u store.UserRow) contract.User {
	return contract.User{
		ID: u.ID.String(), Email: u.Email, Name: u.Name, Status: u.Status,
		UserMetadata: u.UserMetadata, AppMetadata: u.AppMetadata,
		CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt,
	}
}

func groupDTO(g store.GroupRow) contract.Group {
	return contract.Group{
		ID: g.ID.String(), Name: g.Name, Description: g.Description, Status: g.Status,
		CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt,
	}
}

func schemaVersionDTO(version int, spec json.RawMessage, hash string, createdAt time.Time) contract.AttributeSchemaVersion {
	return contract.AttributeSchemaVersion{Version: version, Spec: spec, SpecHash: hash, CreatedAt: createdAt}
}
