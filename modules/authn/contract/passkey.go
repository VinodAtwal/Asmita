package contract

import (
	"context"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

// PasskeyCredential is the read model the admin/self-service surfaces (M2.5)
// render. It carries NO key material and NO user handle.
type PasskeyCredential struct {
	ID             string // authn.webauthn_credentials.id (uuidv7)
	Subject        string // directory user (opaque subject)
	RPID           string // scoping RP ID (informational; tenant implied)
	AAGUID         string // canonical UUID string; "" if unknown
	AAGUIDName     string // from the in-code name map; "" if unknown
	Transports     []string
	Discoverable   bool // credProps.rk (resident/discoverable passkey)
	BackupEligible bool
	BackupState    bool
	UserVerified   bool
	SignCount      int64
	CloneWarning   bool
	// Label is the human name the user gave the credential ("MacBook Pro",
	// 032ec B5 / 000013). Empty when none was set — the page falls back to
	// AAGUIDName.
	Label      string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// PasskeyReader lists a subject's credentials for a tenant. Implemented by
// internal/webauthn.PasskeyStore; consumed by M2.5.
type PasskeyReader interface {
	ListCredentials(ctx context.Context, tenant tenancy.Tenant, subject string) ([]PasskeyCredential, error)
	CountCredentials(ctx context.Context, tenant tenancy.Tenant, subject string) (int, error)
}
