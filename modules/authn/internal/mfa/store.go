package mfa

import (
	"context"
	"errors"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

// Store handles TOTP and backup code persistence
type Store interface {
	SaveTOTPSecret(ctx context.Context, t tenancy.Tenant, userID string, secret string) error
	GetTOTPSecret(ctx context.Context, t tenancy.Tenant, userID string) (string, error)
	DeleteTOTPSecret(ctx context.Context, t tenancy.Tenant, userID string) error
	MarkTOTPVerified(ctx context.Context, t tenancy.Tenant, userID string) error

	SaveBackupCodes(ctx context.Context, t tenancy.Tenant, userID string, hashes []string) error
	GetUnusedBackupCodes(ctx context.Context, t tenancy.Tenant, userID string) ([]string, error)
	UseBackupCode(ctx context.Context, t tenancy.Tenant, userID string, hash string) error
	DeleteBackupCodes(ctx context.Context, t tenancy.Tenant, userID string) error
}

var ErrNotFound = errors.New("mfa: not found")
var ErrCodeUsed = errors.New("mfa: code already used")
