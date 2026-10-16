package directory

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// Provisioner seeds tenants and seed subjects for instance-level jobs
// (conformance, onboarding) on the system_batch pool. It is the only place
// outside directory's own stores that writes directory tables via a contract
// surface (D016 §7.8).
type Provisioner struct {
	pool *pgxpool.Pool
}

func NewProvisioner(pool *pgxpool.Pool) *Provisioner { return &Provisioner{pool: pool} }

func (p *Provisioner) EnsureTenant(ctx context.Context, slug, region string) (contract.Tenant, error) {
	if slug == "" || region == "" {
		return contract.Tenant{}, fmt.Errorf("directory: slug and region are required")
	}
	id, err := uuid.NewV7()
	if err != nil {
		return contract.Tenant{}, err
	}
	if _, err := p.pool.Exec(ctx, `
		INSERT INTO directory.tenants (id, name, region, slug)
		VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, id.String(), slug, region, slug); err != nil {
		return contract.Tenant{}, err
	}
	var t contract.Tenant
	if err := p.pool.QueryRow(ctx, `
		SELECT id::text, region, slug FROM directory.tenants WHERE slug = $1`, slug).
		Scan(&t.ID, &t.Region, &t.Slug); err != nil {
		return contract.Tenant{}, err
	}
	return t, nil
}

func (p *Provisioner) EnsureSeedUser(ctx context.Context, tenant contract.Tenant, subject string) error {
	id, err := uuid.Parse(subject)
	if err != nil {
		return fmt.Errorf("directory: seed subject %q is not a uuid: %w", subject, err)
	}
	_, err = p.pool.Exec(ctx, `
		INSERT INTO directory.users (id, tenant_id, region, email, name)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT (id) DO NOTHING`,
		id.String(), tenant.ID, tenant.Region, subject+"@conformance.invalid", "Conformance Subject")
	return err
}
