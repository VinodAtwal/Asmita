package contract

import (
	"context"
	"encoding/json"
)

// IdentifierRow is one sign-in identifier as B4 renders it (032ec §9.1, C3).
type IdentifierRow struct {
	Type     string `json:"type"` // username | email | phone
	Value    string `json:"value"`
	Verified bool   `json:"verified"` // false ⇒ renders the pending region
	Enabled  bool   `json:"enabled"`  // in the tenant's enabled_identifier_types
}

// AccountProfile is the self-service read model: the identity line B1 draws,
// the current attribute values A7/B2 pre-fill from, the identifiers B4 lists,
// and the flags the security posture strip reports. It carries no
// app_metadata (D-E4's trust split applies to reads too — a self-service
// caller has no business seeing it).
type AccountProfile struct {
	Subject     string `json:"subject"`
	Name        string `json:"name"`
	Username    string `json:"username,omitempty"` // "" when absent
	Email       string `json:"email,omitempty"`    // canonical email, "" when absent
	Phone       string `json:"phone,omitempty"`
	Status      string `json:"status"` // "active" | "disabled"
	Region      string `json:"region"`
	PasswordSet bool   `json:"password_set"`
	// UserMetadata is the subject's own bag FILTERED to readable_by == self
	// (§8 Q1): a hidden attribute's VALUE is as hidden as its label, or
	// Fields would suppress the label while Account leaked the value. The
	// raw bag stays in the directory; Validate loads it itself for the merge.
	UserMetadata json.RawMessage `json:"user_metadata"`
	Identifiers  []IdentifierRow `json:"identifiers"` // B4's list (032ec C3)
	// EnabledIdentifierTypes is the tenant's login_policy set, ordered
	// username → email → phone. B4 needs it because a per-row Enabled flag can
	// only speak for a type the subject ALREADY holds — "this type is enabled
	// but you have none" is exactly the state the change form exists for
	// (032ec §14 C4).
	EnabledIdentifierTypes []string `json:"enabled_identifier_types"`
}

// UserReader is the directory-owned read model behind A7, B1 and B2 (032ea
// §4.3). It returns ErrUserNotFound for an unknown or non-active subject —
// the caller maps that to a 404/302, never to an empty profile (an empty
// profile would render "no name, no email" and look like a real account).
type UserReader interface {
	Account(ctx context.Context, tenantID, subject string) (AccountProfile, error)
}
