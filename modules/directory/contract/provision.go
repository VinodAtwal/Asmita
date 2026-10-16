package contract

import "context"

// Provisioner is the directory-owned seeding surface. Composition roots use it
// so no other module ever writes directory tables (D016 §7.8).
type Provisioner interface {
	EnsureTenant(ctx context.Context, slug, region string) (Tenant, error)
	EnsureSeedUser(ctx context.Context, tenant Tenant, subject string) error
}
