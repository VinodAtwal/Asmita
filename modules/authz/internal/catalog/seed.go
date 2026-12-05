package catalog

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

// PermissionSpec is one builtin catalog row as the seed table declares it
// (`036a` §3.3). Resource is stored, not derived, but U6 pins it to equal
// the name prefix before the last dot.
type PermissionSpec struct {
	Name        string
	Resource    string
	Description string
	IsSystem    bool
}

// sys wraps a spec as a system permission (every builtin is one — U6
// asserts all 25 IsSystem).
func sys(name, resource, description string) PermissionSpec {
	return PermissionSpec{Name: name, Resource: resource, Description: description, IsSystem: true}
}

// BuiltinPermissions is the platform's 25-permission catalog: the console
// copy `024b` renders, all is_system, all bound to tenant-admin at seed.
// The name format is singular resource + dotted <resource>.<verb> (§8 Q1).
var BuiltinPermissions = []PermissionSpec{
	sys("user.read", "user", "List and view users"),
	sys("user.write", "user", "Create and update users"),
	sys("user.delete", "user", "Deactivate users"),
	sys("group.read", "group", "List and view groups"),
	sys("group.write", "group", "Create and update groups"),
	sys("group.delete", "group", "Delete groups"),
	sys("role.read", "role", "List and view roles"),
	sys("role.write", "role", "Create and update roles"),
	sys("role.delete", "role", "Delete roles"),
	sys("permission.read", "permission", "View the permission catalog"),
	sys("session.read", "session", "List sessions"),
	sys("session.delete", "session", "Revoke sessions"),
	sys("client.read", "client", "List OIDC clients"),
	sys("client.write", "client", "Create and update OIDC clients"),
	sys("identity_provider.read", "identity_provider", "List identity providers"),
	sys("identity_provider.write", "identity_provider", "Create and update identity providers"),
	sys("signing_key.read", "signing_key", "View signing keys"),
	sys("signing_key.write", "signing_key", "Rotate signing keys"),
	sys("attribute_schema.read", "attribute_schema", "View the attribute schema"),
	sys("attribute_schema.write", "attribute_schema", "Publish the attribute schema"),
	sys("tenant_config.read", "tenant_config", "View tenant configuration"),
	sys("tenant_config.write", "tenant_config", "Update tenant configuration"),
	sys("audit.read", "audit", "View the audit log"),
	sys("provisioning.read", "provisioning", "View provisioning status"),
	sys("provisioning.write", "provisioning", "Run provisioning operations"),
}

// SeedBuiltinTx provisions the platform catalog for one tenant on the
// caller's tx (`036a` §3.3, four idempotent steps): the 25 system
// permissions, the `tenant-admin` role bound to all of them, and
// policy_state at version 1. Every write is ON CONFLICT DO NOTHING, so
// re-runs are no-ops that change nothing, bump nothing and audit nothing
// (data-only seed, no audit row). The caller (authz.SeedBuiltin) owns the
// tx and the system_batch pool.
func SeedBuiltinTx(ctx context.Context, tx pgx.Tx, t tenancy.Tenant) error {
	// 1. the 25 permissions.
	for _, p := range BuiltinPermissions {
		id, err := ids.New()
		if err != nil {
			return fmt.Errorf("catalog: new permission id: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO authz.permissions (id, tenant_id, region, name, resource, description, is_system)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (tenant_id, lower(name)) DO NOTHING`,
			id, t.ID, t.Region, p.Name, p.Resource, p.Description, p.IsSystem); err != nil {
			return fmt.Errorf("catalog: seed permission %s: %w", p.Name, err)
		}
	}

	// 2. the tenant-admin system role.
	roleID, err := ids.New()
	if err != nil {
		return fmt.Errorf("catalog: new role id: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO authz.roles (id, tenant_id, region, name, description, is_system)
		VALUES ($1, $2, $3, 'tenant-admin', 'Platform administrator — all system permissions', true)
		ON CONFLICT (tenant_id, lower(name)) DO NOTHING`,
		roleID, t.ID, t.Region); err != nil {
		return fmt.Errorf("catalog: seed tenant-admin: %w", err)
	}
	// The role row may pre-exist (re-seed); resolve the live id.
	if err := tx.QueryRow(ctx,
		`SELECT id FROM authz.roles WHERE tenant_id = $1 AND lower(name) = 'tenant-admin'`,
		t.ID).Scan(&roleID); err != nil {
		return fmt.Errorf("catalog: resolve tenant-admin: %w", err)
	}

	// 3. bind all 25 to tenant-admin (one statement over the live ids).
	names := make([]string, len(BuiltinPermissions))
	for i, p := range BuiltinPermissions {
		names[i] = strings.ToLower(p.Name)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO authz.role_permissions (tenant_id, region, role_id, permission_id)
		SELECT $1, $2, $3, p.id
		FROM authz.permissions p
		WHERE p.tenant_id = $1 AND lower(p.name) = ANY($4)
		ON CONFLICT DO NOTHING`,
		t.ID, t.Region, roleID, names); err != nil {
		return fmt.Errorf("catalog: bind tenant-admin permissions: %w", err)
	}

	// 4. policy_state at version 1.
	if _, err := tx.Exec(ctx, `
		INSERT INTO authz.policy_state (tenant_id, region, version)
		VALUES ($1, $2, 1)
		ON CONFLICT (tenant_id) DO NOTHING`,
		t.ID, t.Region); err != nil {
		return fmt.Errorf("catalog: seed policy_state: %w", err)
	}
	return nil
}
