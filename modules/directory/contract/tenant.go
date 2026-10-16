package contract

import (
	"context"
	"errors"
)

// Tenant is the tenant registry entry other modules are allowed to see: the
// internal id used by TenantCtx/RLS, the region, and the URL-safe slug that
// forms a tenant's OIDC issuer (D016 §7.3).
type Tenant struct {
	ID     string
	Region string
	Slug   string
}

// ErrTenantNotFound is returned by TenantResolver.ResolveBySlug when no tenant
// carries the slug. Callers must deny closed on it (never fall back to a
// default tenant).
var ErrTenantNotFound = errors.New("directory: tenant not found")

// TenantResolver maps an issuer slug to its tenant. The authn module consumes
// this surface; the directory module owns the implementation (D016 §7.3).
type TenantResolver interface {
	ResolveBySlug(ctx context.Context, slug string) (Tenant, error)
}
