// Package contract is the directory module's public edge: wire DTOs only (no
// pgx, no internal imports). The HTTP handlers marshal these; other modules may
// import them without taking a dependency on directory internals.
package contract

import (
	"encoding/json"
	"time"
)

// User is the admin representation of a directory user.
type User struct {
	ID           string          `json:"id"`
	Email        string          `json:"email"`
	Name         string          `json:"name"`
	Status       string          `json:"status"`
	UserMetadata json.RawMessage `json:"user_metadata"`
	AppMetadata  json.RawMessage `json:"app_metadata"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

// CreateUserRequest is the POST /admin/v1/users body.
type CreateUserRequest struct {
	Email        string          `json:"email"`
	Name         string          `json:"name"`
	Username     string          `json:"username,omitempty"`
	Password     string          `json:"password,omitempty"`
	UserMetadata json.RawMessage `json:"user_metadata,omitempty"`
	AppMetadata  json.RawMessage `json:"app_metadata,omitempty"`
}

// UpdateUserRequest is the PATCH /admin/v1/users/{id} body; nil = leave.
type UpdateUserRequest struct {
	Name         *string          `json:"name,omitempty"`
	Email        *string          `json:"email,omitempty"`
	Status       *string          `json:"status,omitempty"`
	UserMetadata *json.RawMessage `json:"user_metadata,omitempty"`
	AppMetadata  *json.RawMessage `json:"app_metadata,omitempty"`
}

// Group is the admin representation of a directory group.
type Group struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// CreateGroupRequest is the POST /admin/v1/groups body.
type CreateGroupRequest struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// UpdateGroupRequest is the PATCH /admin/v1/groups/{id} body; nil = leave.
type UpdateGroupRequest struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
}

// Membership is the admin representation of one active membership.
type Membership struct {
	UserID  string `json:"user_id"`
	GroupID string `json:"group_id"`
	Status  string `json:"status"`
}

// AddMemberRequest is the POST /admin/v1/groups/{id}/members body.
type AddMemberRequest struct {
	UserID string `json:"user_id"`
}

// AttributeSchemaVersion is one published (immutable) schema version.
type AttributeSchemaVersion struct {
	Version   int             `json:"version"`
	Spec      json.RawMessage `json:"spec"`
	SpecHash  string          `json:"spec_hash"`
	CreatedAt time.Time       `json:"created_at"`
}

// PublishSchemaRequest is the POST /admin/v1/attribute-schema body.
type PublishSchemaRequest struct {
	Spec json.RawMessage `json:"spec"`
}

// ListResponse is the paginated envelope for list endpoints.
type ListResponse[T any] struct {
	Items  []T `json:"items"`
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}
