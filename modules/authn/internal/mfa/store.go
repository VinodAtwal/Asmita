package mfa

import (
	"context"
	"errors"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

// Store is the MFA persistence seam (032d D13). Every method executes inside
// tenancy.Begin (SET LOCAL app.tenant_id/region — FORCE RLS) and mutations
// write their in-tx audit row (rule 3).
type Store interface {
	// GetTOTPSecret returns the sealed secret and whether it is verified.
	// No row ⇒ ErrNotFound.
	GetTOTPSecret(ctx context.Context, t tenancy.Tenant, userID string) (sealed string, verified bool, err error)
	// SaveTOTP inserts the pending (unverified) secret. An existing row is
	// untouched (ON CONFLICT DO NOTHING) — refresh must not rotate the QR.
	SaveTOTP(ctx context.Context, t tenancy.Tenant, userID, sealed string) error
	// MarkTOTPVerified sets verified_at (one tx; audit authn.mfa.enrolled).
	MarkTOTPVerified(ctx context.Context, t tenancy.Tenant, userID string) error
	// SaveBackupCodes replaces the subject's set (DELETE + batch INSERT, one tx;
	// audit authn.mfa.backup_codes_issued). Reuse = the B7 regenerate.
	SaveBackupCodes(ctx context.Context, t tenancy.Tenant, userID string, hashes []string) error
	// GetUnusedBackupCodeHashes lists active hashes (used_at IS NULL).
	GetUnusedBackupCodeHashes(ctx context.Context, t tenancy.Tenant, userID string) ([]string, error)
	// UseBackupCode marks one code used atomically
	// (UPDATE … WHERE code_hash = $3 AND used_at IS NULL); 0 rows ⇒ ErrCodeUsed
	// (concurrent double-spend rolls the tx — and its audit — back).
	UseBackupCode(ctx context.Context, t tenancy.Tenant, userID, hash string) error
}

var ErrNotFound = errors.New("mfa: not found")
var ErrCodeUsed = errors.New("mfa: code already used")
