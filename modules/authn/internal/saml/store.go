package saml

import (
	"context"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

// IDPConfig represents a SAML Identity Provider configuration
type IDPConfig struct {
	TenantID    tenancy.Tenant
	EntityID    string
	Metadata    []byte
	Certificate string
	SSOURL      string
	Enabled     bool
}

// Store handles SAML IdP configuration
type Store interface {
	GetIDP(ctx context.Context, t tenancy.Tenant) (*IDPConfig, error)
	ListIDPs(ctx context.Context, t tenancy.Tenant) ([]*IDPConfig, error)
	SaveIDP(ctx context.Context, t tenancy.Tenant, cfg *IDPConfig) error
}
