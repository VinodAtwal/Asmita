// Package catalog owns the RBAC permission catalog: roles, their permission
// bindings, principal assignments and the policy version counter (M3.1,
// `036a` §3). All authz SQL lives here (STRUCTURE rule 2 — one owner per
// store).
//
// Transaction model (`036a` §3.5): READS open their own RLS-scoped tx via
// tenancy.Begin on the tenant pool; MUTATIONS take the caller's tx as an
// extra parameter and run the full spine on it — write → bumpPolicyVersion →
// RecordAudit → commit by the caller (STRUCTURE rule 3: one tx, audit
// append-only, no outbox in M3.1 / SD3).
package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// Sentinel errors — one sentinel ⇒ one HTTP status (P3, `036a` §3.6):
// ErrNotFound and ErrUnknownPermission both map to 404 (the latter only ever
// arises on an addressed permission path segment), ErrConflict and
// ErrSystemRole both to 409 (the latter always with its detail), ErrInvalid
// to 422 with a field error.
var (
	ErrNotFound          = errors.New("catalog: not found")
	ErrConflict          = errors.New("catalog: conflict")
	ErrSystemRole        = errors.New("catalog: system role")
	ErrInvalid           = errors.New("catalog: invalid input")
	ErrUnknownPermission = errors.New("catalog: unknown permission")
)

// OpError wraps a sentinel with the HTTP-facing detail and (for ErrInvalid)
// the offending field. Unwrap returns the Kind, so errors.Is matches the
// sentinel and httpapi maps exactly one status; errors.As recovers Field and
// Detail for the problem body. Every error this package returns is an
// *OpError (constructors below); bare sentinels exist for tests only.
type OpError struct {
	Kind   error
	Field  string
	Detail string
}

func (e *OpError) Error() string { return e.Detail }
func (e *OpError) Unwrap() error { return e.Kind }

func opErr(kind error, detail string) *OpError {
	return &OpError{Kind: kind, Detail: detail}
}

func opErrField(kind error, field, detail string) *OpError {
	return &OpError{Kind: kind, Field: field, Detail: detail}
}

// Audit actions — the SAME seven strings double as the policy_version bump
// reason (U7 pins the two tables to be one table; `036a` §3.4 lists the
// reasons as the unprefixed shorthand of these).
const (
	ActionRoleCreate        = "authz.role.create"
	ActionRoleUpdate        = "authz.role.update"
	ActionRoleDelete        = "authz.role.delete"
	ActionPermissionGranted = "authz.permission.granted"
	ActionPermissionRevoked = "authz.permission.revoked"
	ActionAssignmentAdded   = "authz.assignment.added"
	ActionAssignmentRemoved = "authz.assignment.removed"
)

// Name rules (`036a` §3.6, `024b` C7): role names are display-ish,
// case-insensitively unique per tenant (lookups go through lower(name)),
// 1–64 chars, charset [A-Za-z0-9._-] with an alphanumeric first char.
// Description is capped at 512 chars (U1 boundary rows).
var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

const maxDescription = 512

// isReserved reports whether name collides with the seeded tenant-admin role,
// case-insensitively (U2: tenant-admin and Tenant-Admin reserved; admin and
// tenant-admin2 are not).
func isReserved(name string) bool {
	return strings.EqualFold(name, "tenant-admin")
}

// Role is one catalog role with computed binding/assignment counts
// (research Q9: COUNT subqueries, no stored counters).
type Role struct {
	ID              string // uuid as string (JSON-ready)
	Name            string
	Description     string
	IsSystem        bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
	PermissionCount int64
	UserCount       int64
	GroupCount      int64
}

// RoleDetail is one role as GET /admin/v1/roles/{role} returns it: the row
// plus its bound permissions and assignment ids. Display names and the
// Missing flag are resolved in httpapi through the §3.8 PrincipalReader seam
// (the store never reads directory tables).
type RoleDetail struct {
	Role        Role
	Permissions []Permission
	Users       []AssignmentRef
	Groups      []AssignmentRef
}

// Permission is one catalog permission. BoundTo is the number of roles
// granting it (`024b` catalog column).
type Permission struct {
	ID          string
	Name        string
	Resource    string
	Description string
	IsSystem    bool
	BoundTo     int64
}

// AssignmentRef is one assignment target id as the store returns it (Missing
// is always false from the store — the seam fills it in at read time).
type AssignmentRef struct {
	ID      string
	Missing bool
}

// ListQuery is the validated list input: q ≤ 256 chars (bounds the LIKE
// pattern), limit 1..200 (clamped), offset ≥ 0 — parsed by httpapi.
type ListQuery struct {
	Search string
	Limit  int
	Offset int
}

// CreateRoleInput is the POST /admin/v1/roles body after JSON decoding.
type CreateRoleInput struct {
	Name        string
	Description string
	Permissions []string
}

// UpdateRoleInput is the PATCH body: a nil pointer means absent (unchanged);
// a present-but-null field is rejected by httpapi before it gets here.
type UpdateRoleInput struct {
	Name        *string
	Description *string
}

// Store is the catalog's data access. pool is the TENANT pool (RLS-scoped);
// audit and log are the module's deps (audit rows are written in-tx by the
// mutation spine; log carries mutation outcomes).
type Store struct {
	pool  *pgxpool.Pool
	audit auditcontract.AuditRecorder
	log   *slog.Logger
}

// NewStore returns the catalog store over pool.
func NewStore(pool *pgxpool.Pool, audit auditcontract.AuditRecorder, log *slog.Logger) *Store {
	return &Store{pool: pool, audit: audit, log: log}
}

// ---------- reads (own tx via tenancy.Begin; §3.5) ----------

// ListRoles returns the tenant's roles (paged, computed counts) plus the
// unpaged total.
func (s *Store) ListRoles(ctx context.Context, t tenancy.Tenant, q ListQuery) ([]Role, int64, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return nil, 0, fmt.Errorf("catalog: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const listSQL = `
		SELECT r.id, r.name, r.description, r.is_system, r.created_at, r.updated_at,
		       (SELECT count(*) FROM authz.role_permissions     rp WHERE rp.tenant_id = r.tenant_id AND rp.role_id = r.id),
		       (SELECT count(*) FROM authz.role_user_assignments  ua WHERE ua.tenant_id = r.tenant_id AND ua.role_id = r.id),
		       (SELECT count(*) FROM authz.role_group_assignments ga WHERE ga.tenant_id = r.tenant_id AND ga.role_id = r.id)
		FROM authz.roles r
		WHERE ($1 = '' OR lower(r.name) LIKE '%' || lower($1) || '%')
		ORDER BY r.created_at DESC, r.id
		LIMIT $2 OFFSET $3`
	rows, err := tx.Query(ctx, listSQL, q.Search, q.Limit, q.Offset)
	if err != nil {
		return nil, 0, fmt.Errorf("catalog: list roles: %w", err)
	}
	defer rows.Close()
	roles := []Role{}
	for rows.Next() {
		var r Role
		if err := rows.Scan(&r.ID, &r.Name, &r.Description, &r.IsSystem, &r.CreatedAt, &r.UpdatedAt,
			&r.PermissionCount, &r.UserCount, &r.GroupCount); err != nil {
			return nil, 0, fmt.Errorf("catalog: scan role: %w", err)
		}
		roles = append(roles, r)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("catalog: list roles rows: %w", err)
	}

	var total int64
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM authz.roles WHERE ($1 = '' OR lower(name) LIKE '%' || lower($1) || '%')`,
		q.Search).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("catalog: count roles: %w", err)
	}
	return roles, total, nil
}

// GetRole resolves one role by (case-insensitive) name with its bound
// permissions and assignment ids. ErrNotFound when the name is unknown.
func (s *Store) GetRole(ctx context.Context, t tenancy.Tenant, name string) (RoleDetail, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return RoleDetail{}, fmt.Errorf("catalog: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	role, err := getRoleTx(ctx, tx, t, name)
	if err != nil {
		return RoleDetail{}, err
	}

	permRows, err := tx.Query(ctx, `
		SELECT p.name, p.resource, p.description
		FROM authz.role_permissions rp
		JOIN authz.permissions p ON p.tenant_id = rp.tenant_id AND p.id = rp.permission_id
		WHERE rp.tenant_id = $1 AND rp.role_id = $2
		ORDER BY p.name`, t.ID, role.ID)
	if err != nil {
		return RoleDetail{}, fmt.Errorf("catalog: role permissions: %w", err)
	}
	defer permRows.Close()
	detail := RoleDetail{Role: role, Permissions: []Permission{}, Users: []AssignmentRef{}, Groups: []AssignmentRef{}}
	for permRows.Next() {
		var p Permission
		if err := permRows.Scan(&p.Name, &p.Resource, &p.Description); err != nil {
			return RoleDetail{}, fmt.Errorf("catalog: scan permission: %w", err)
		}
		detail.Permissions = append(detail.Permissions, p)
	}
	if err := permRows.Err(); err != nil {
		return RoleDetail{}, fmt.Errorf("catalog: role permissions rows: %w", err)
	}

	for _, target := range []struct {
		table string
		idCol string
		dest  *[]AssignmentRef
	}{
		{"authz.role_user_assignments", "user_id", &detail.Users},
		{"authz.role_group_assignments", "group_id", &detail.Groups},
	} {
		rows, err := tx.Query(ctx,
			`SELECT `+target.idCol+` FROM `+target.table+` WHERE tenant_id = $1 AND role_id = $2 ORDER BY assigned_at, `+target.idCol,
			t.ID, role.ID)
		if err != nil {
			return RoleDetail{}, fmt.Errorf("catalog: role assignments: %w", err)
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return RoleDetail{}, fmt.Errorf("catalog: scan assignment: %w", err)
			}
			*target.dest = append(*target.dest, AssignmentRef{ID: id})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return RoleDetail{}, fmt.Errorf("catalog: role assignments rows: %w", err)
		}
	}
	return detail, nil
}

// ListPermissions returns the tenant's permissions (paged) plus the unpaged
// total; BoundTo is the number of roles granting each.
func (s *Store) ListPermissions(ctx context.Context, t tenancy.Tenant, q ListQuery) ([]Permission, int64, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return nil, 0, fmt.Errorf("catalog: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const listSQL = `
		SELECT p.id, p.name, p.resource, p.description, p.is_system,
		       (SELECT count(*) FROM authz.role_permissions rp WHERE rp.tenant_id = p.tenant_id AND rp.permission_id = p.id)
		FROM authz.permissions p
		WHERE ($1 = '' OR lower(p.name) LIKE '%' || lower($1) || '%')
		ORDER BY p.name, p.id
		LIMIT $2 OFFSET $3`
	rows, err := tx.Query(ctx, listSQL, q.Search, q.Limit, q.Offset)
	if err != nil {
		return nil, 0, fmt.Errorf("catalog: list permissions: %w", err)
	}
	defer rows.Close()
	perms := []Permission{}
	for rows.Next() {
		var p Permission
		if err := rows.Scan(&p.ID, &p.Name, &p.Resource, &p.Description, &p.IsSystem, &p.BoundTo); err != nil {
			return nil, 0, fmt.Errorf("catalog: scan permission: %w", err)
		}
		perms = append(perms, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("catalog: list permissions rows: %w", err)
	}

	var total int64
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM authz.permissions WHERE ($1 = '' OR lower(name) LIKE '%' || lower($1) || '%')`,
		q.Search).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("catalog: count permissions: %w", err)
	}
	return perms, total, nil
}

// PolicyVersion returns the tenant's policy_version, 0 when the row does not
// exist yet (the seed creates it at 1).
func (s *Store) PolicyVersion(ctx context.Context, t tenancy.Tenant) (int64, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return 0, fmt.Errorf("catalog: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var v int64
	err = tx.QueryRow(ctx, `SELECT version FROM authz.policy_state WHERE tenant_id = $1`, t.ID).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("catalog: policy version: %w", err)
	}
	return v, nil
}

// EvalResult is the outcome of one catalog evaluation (`036b` §3.5).
type EvalResult struct {
	Known   bool // a permission row exists for the action (else unknown_action)
	Granted bool // an assignment path exists (meaningless when !Known)
}

// Granted evaluates whether the tenant user holds the named permission.
// userID must be a parsed uuid (PDP parses first); groupIDs may be empty.
// Own tx via tenancy.Begin (`036a` §3.5 read pattern — `PolicyVersion`
// precedent); RLS + explicit tenant_id (I6). The action name matches
// case-insensitively via lower(name) = lower($2) — the write path's
// predicate (resolvePermission) and the ux_permissions_tenant_name
// expression index; an exact match would miss the index and disagree with
// the write path.
func (s *Store) Granted(ctx context.Context, t tenancy.Tenant, action string,
	userID uuid.UUID, groupIDs []uuid.UUID) (EvalResult, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return EvalResult{}, fmt.Errorf("catalog: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var r EvalResult
	err = tx.QueryRow(ctx, `
WITH perm AS (
    SELECT id
      FROM authz.permissions
     WHERE tenant_id = $1
       AND lower(name) = lower($2)
)
SELECT EXISTS (SELECT 1 FROM perm) AS known,
       COALESCE((
           SELECT EXISTS (
               SELECT 1
                 FROM perm p
                 JOIN authz.role_permissions rp
                   ON rp.tenant_id    = $1
                  AND rp.permission_id = p.id
                WHERE EXISTS (
                          SELECT 1 FROM authz.role_user_assignments rua
                           WHERE rua.tenant_id = rp.tenant_id
                             AND rua.role_id   = rp.role_id
                             AND rua.user_id   = $3
                      )
                   OR EXISTS (
                          SELECT 1 FROM authz.role_group_assignments rga
                           WHERE rga.tenant_id = rp.tenant_id
                             AND rga.role_id   = rp.role_id
                             AND rga.group_id  = ANY($4::uuid[])
                      )
           )
       ), false) AS granted`,
		t.ID, action, userID, groupIDs).Scan(&r.Known, &r.Granted)
	if err != nil {
		return EvalResult{}, fmt.Errorf("catalog: granted: %w", err)
	}
	return r, nil
}

// ---------- mutations (caller's tx; §3.5) ----------

// CreateRole validates the payload, resolves every named permission (unknown
// ⇒ ErrInvalid field "permissions"), inserts the role + bindings, bumps the
// policy version and audits — all on the caller's tx.
func (s *Store) CreateRole(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, in CreateRoleInput) (Role, error) {
	if err := validateName(in.Name); err != nil {
		return Role{}, err
	}
	if err := validateDescription(in.Description); err != nil {
		return Role{}, err
	}
	if isReserved(in.Name) {
		return Role{}, opErr(ErrConflict, "role name is reserved")
	}

	perms := dedupeLower(in.Permissions)
	found, err := s.lookupPermissions(ctx, tx, t, perms)
	if err != nil {
		return Role{}, err
	}
	for _, p := range perms {
		if _, ok := found[strings.ToLower(p)]; !ok {
			return Role{}, opErrField(ErrInvalid, "permissions", "unknown permission: "+p)
		}
	}

	roleID, err := ids.New()
	if err != nil {
		return Role{}, fmt.Errorf("catalog: new role id: %w", err)
	}
	var createdAt, updatedAt time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO authz.roles (id, tenant_id, region, name, description, is_system)
		VALUES ($1, $2, $3, $4, $5, false)
		ON CONFLICT (tenant_id, lower(name)) DO NOTHING
		RETURNING created_at, updated_at`,
		roleID, t.ID, t.Region, in.Name, in.Description).
		Scan(&createdAt, &updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Role{}, opErr(ErrConflict, "role name already exists")
	}
	if err != nil {
		return Role{}, fmt.Errorf("catalog: insert role: %w", err)
	}

	for _, p := range perms {
		permID := found[strings.ToLower(p)]
		if _, err := tx.Exec(ctx, `
			INSERT INTO authz.role_permissions (tenant_id, region, role_id, permission_id)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT DO NOTHING`,
			t.ID, t.Region, roleID, permID); err != nil {
			return Role{}, fmt.Errorf("catalog: bind permission: %w", err)
		}
	}

	if err := s.bumpPolicyVersion(ctx, tx, t, ActionRoleCreate); err != nil {
		return Role{}, err
	}
	if err := s.recordMutation(ctx, tx, t, ActionRoleCreate, "role/"+roleID, map[string]any{
		"resource_type": "role",
		"resource_id":   roleID,
		"name":          in.Name,
		"description":   in.Description,
		"permissions":   perms,
	}); err != nil {
		return Role{}, err
	}
	s.log.Info("authz.role.create", "role_id", roleID, "name", in.Name)

	return Role{
		ID: roleID, Name: in.Name, Description: in.Description, IsSystem: false,
		CreatedAt: createdAt, UpdatedAt: updatedAt,
		PermissionCount: int64(len(perms)),
	}, nil
}

// UpdateRole applies a PATCH: a nil field is absent (unchanged), both absent
// is a no-op (200, no write/bump/audit — §3.6 edge table), a system role
// cannot be renamed (ErrSystemRole), and a rename onto an existing name
// (incl. case-only) hits the lower(name) unique index ⇒ ErrConflict.
func (s *Store) UpdateRole(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, name string, in UpdateRoleInput) (Role, error) {
	current, err := getRoleTx(ctx, tx, t, name)
	if err != nil {
		return Role{}, err
	}

	nameChanged := in.Name != nil && *in.Name != current.Name
	descChanged := in.Description != nil && *in.Description != current.Description

	if current.IsSystem && nameChanged {
		return Role{}, opErr(ErrSystemRole, "the system role cannot be renamed")
	}
	if nameChanged {
		if err := validateName(*in.Name); err != nil {
			return Role{}, err
		}
		if isReserved(*in.Name) {
			return Role{}, opErr(ErrConflict, "role name is reserved")
		}
	}
	if descChanged {
		if err := validateDescription(*in.Description); err != nil {
			return Role{}, err
		}
	}
	if !nameChanged && !descChanged {
		return current, nil // no-op PATCH: no write, no bump, no audit
	}

	newName, newDesc := current.Name, current.Description
	if nameChanged {
		newName = *in.Name
	}
	if descChanged {
		newDesc = *in.Description
	}
	var updatedAt time.Time
	err = tx.QueryRow(ctx, `
		UPDATE authz.roles SET name = $3, description = $4, updated_at = now()
		WHERE tenant_id = $1 AND id = $2
		RETURNING updated_at`,
		t.ID, current.ID, newName, newDesc).Scan(&updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Role{}, opErr(ErrNotFound, "role not found")
	}
	if err != nil {
		if isUniqueViolation(err) {
			return Role{}, opErr(ErrConflict, "role name already exists")
		}
		return Role{}, fmt.Errorf("catalog: update role: %w", err)
	}

	changed := []string{}
	oldName := ""
	if nameChanged {
		changed = append(changed, "name")
		oldName = current.Name
	}
	if descChanged {
		changed = append(changed, "description")
	}
	if err := s.bumpPolicyVersion(ctx, tx, t, ActionRoleUpdate); err != nil {
		return Role{}, err
	}
	payload := map[string]any{
		"resource_type": "role",
		"resource_id":   current.ID,
		"name":          newName,
		"changed":       changed,
	}
	if oldName != "" {
		payload["old_name"] = oldName
	}
	if err := s.recordMutation(ctx, tx, t, ActionRoleUpdate, "role/"+current.ID, payload); err != nil {
		return Role{}, err
	}
	s.log.Info("authz.role.update", "role_id", current.ID, "name", newName, "changed", changed)

	current.Name = newName
	current.Description = newDesc
	current.UpdatedAt = updatedAt
	return current, nil
}

// DeleteRole removes the role (CASCADE clears its bindings and assignments),
// bumping and auditing the PRE-DELETE counts (I9). The system role cannot be
// deleted (ErrSystemRole).
func (s *Store) DeleteRole(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, name string) error {
	role, err := getRoleTx(ctx, tx, t, name)
	if err != nil {
		return err
	}
	if role.IsSystem {
		return opErr(ErrSystemRole, "the system role cannot be deleted")
	}

	tag, err := tx.Exec(ctx, `DELETE FROM authz.roles WHERE tenant_id = $1 AND id = $2`, t.ID, role.ID)
	if err != nil {
		return fmt.Errorf("catalog: delete role: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return opErr(ErrNotFound, "role not found")
	}

	if err := s.bumpPolicyVersion(ctx, tx, t, ActionRoleDelete); err != nil {
		return err
	}
	if err := s.recordMutation(ctx, tx, t, ActionRoleDelete, "role/"+role.ID, map[string]any{
		"resource_type":    "role",
		"resource_id":      role.ID,
		"name":             role.Name,
		"permission_count": role.PermissionCount,
		"user_count":       role.UserCount,
		"group_count":      role.GroupCount,
	}); err != nil {
		return err
	}
	s.log.Info("authz.role.delete", "role_id", role.ID, "name", role.Name)
	return nil
}

// GrantPermission binds a permission to the role. Unknown permission ⇒
// ErrNotFound (body field, not an addressed path segment); system role ⇒
// ErrSystemRole; already bound ⇒ ErrConflict.
func (s *Store) GrantPermission(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, roleName, permissionName string) error {
	role, err := getRoleTx(ctx, tx, t, roleName)
	if err != nil {
		return err
	}
	if role.IsSystem {
		return opErr(ErrSystemRole, "the system role's permissions are fixed at seed")
	}
	perm, err := resolvePermission(ctx, tx, t, permissionName)
	if err != nil {
		return err
	}

	tag, err := tx.Exec(ctx, `
		INSERT INTO authz.role_permissions (tenant_id, region, role_id, permission_id)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT DO NOTHING`,
		t.ID, t.Region, role.ID, perm.id)
	if err != nil {
		return fmt.Errorf("catalog: grant permission: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return opErr(ErrConflict, "permission is already granted to this role")
	}

	if err := s.bumpPolicyVersion(ctx, tx, t, ActionPermissionGranted); err != nil {
		return err
	}
	if err := s.recordMutation(ctx, tx, t, ActionPermissionGranted, "role/"+role.ID, map[string]any{
		"resource_type": "permission",
		"resource_id":   perm.id,
		"role":          role.Name,
		"permission":    perm.name,
	}); err != nil {
		return err
	}
	s.log.Info("authz.permission.granted", "role_id", role.ID, "permission", perm.name)
	return nil
}

// RevokePermission unbinds a permission. The addressed path segment is what
// makes an unknown name ErrUnknownPermission (404), not ErrInvalid; an
// unbound-but-existing permission is ErrNotFound.
func (s *Store) RevokePermission(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, roleName, permissionName string) error {
	role, err := getRoleTx(ctx, tx, t, roleName)
	if err != nil {
		return err
	}
	if role.IsSystem {
		return opErr(ErrSystemRole, "the system role's permissions are fixed at seed")
	}
	perm, err := resolvePermission(ctx, tx, t, permissionName)
	if err != nil {
		// Addressed sub-resource: unknown name ⇒ 404 with the unknown
		// sentinel (F3 split — never ErrInvalid for a path segment).
		if errors.Is(err, ErrNotFound) {
			return opErr(ErrUnknownPermission, "unknown permission: "+permissionName)
		}
		return err
	}

	tag, err := tx.Exec(ctx, `
		DELETE FROM authz.role_permissions
		WHERE tenant_id = $1 AND role_id = $2 AND permission_id = $3`,
		t.ID, role.ID, perm.id)
	if err != nil {
		return fmt.Errorf("catalog: revoke permission: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return opErr(ErrNotFound, "permission is not granted to this role")
	}

	if err := s.bumpPolicyVersion(ctx, tx, t, ActionPermissionRevoked); err != nil {
		return err
	}
	if err := s.recordMutation(ctx, tx, t, ActionPermissionRevoked, "role/"+role.ID, map[string]any{
		"resource_type": "permission",
		"resource_id":   perm.id,
		"role":          role.Name,
		"permission":    perm.name,
	}); err != nil {
		return err
	}
	s.log.Info("authz.permission.revoked", "role_id", role.ID, "permission", perm.name)
	return nil
}

// AssignUser binds the role to a user id. Existence/active validation runs
// in httpapi through the §3.8 seam BEFORE this call (F7); a duplicate is
// ErrConflict with 024b's copy.
func (s *Store) AssignUser(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, roleName string, userID string) error {
	return s.assign(ctx, tx, t, roleName, "user", userID, "authz.role_user_assignments",
		"That user already has this role.")
}

// UnassignUser removes the user binding. An assignment that does not exist
// (incl. an orphan — the user was deleted after assignment) is ErrNotFound;
// no seam check here so orphans stay cleanable (build decision).
func (s *Store) UnassignUser(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, roleName string, userID string) error {
	return s.unassign(ctx, tx, t, roleName, "user", userID, "authz.role_user_assignments")
}

// AssignGroup binds the role to a group id (F7 seam check happens in
// httpapi); duplicate ⇒ ErrConflict with 024b's copy.
func (s *Store) AssignGroup(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, roleName string, groupID string) error {
	return s.assign(ctx, tx, t, roleName, "group", groupID, "authz.role_group_assignments",
		"That group already has this role.")
}

// UnassignGroup removes the group binding (orphan-cleanable, as UnassignUser).
func (s *Store) UnassignGroup(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, roleName string, groupID string) error {
	return s.unassign(ctx, tx, t, roleName, "group", groupID, "authz.role_group_assignments")
}

func (s *Store) assign(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, roleName, principalType, principalID, table, dupDetail string) error {
	role, err := getRoleTx(ctx, tx, t, roleName)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx,
		`INSERT INTO `+table+` (tenant_id, region, role_id, `+principalType+`_id)
		 VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
		t.ID, t.Region, role.ID, principalID)
	if err != nil {
		return fmt.Errorf("catalog: assign %s: %w", principalType, err)
	}
	if tag.RowsAffected() == 0 {
		return opErr(ErrConflict, dupDetail)
	}
	if err := s.bumpPolicyVersion(ctx, tx, t, ActionAssignmentAdded); err != nil {
		return err
	}
	if err := s.recordMutation(ctx, tx, t, ActionAssignmentAdded, "role/"+role.ID, map[string]any{
		"resource_type":  "assignment",
		"resource_id":    role.ID,
		"role":           role.Name,
		"principal_type": principalType,
		"principal_id":   principalID,
	}); err != nil {
		return err
	}
	s.log.Info("authz.assignment.added", "role_id", role.ID, "principal_type", principalType, "principal_id", principalID)
	return nil
}

func (s *Store) unassign(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, roleName, principalType, principalID, table string) error {
	role, err := getRoleTx(ctx, tx, t, roleName)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx,
		`DELETE FROM `+table+` WHERE tenant_id = $1 AND role_id = $2 AND `+principalType+`_id = $3`,
		t.ID, role.ID, principalID)
	if err != nil {
		return fmt.Errorf("catalog: unassign %s: %w", principalType, err)
	}
	if tag.RowsAffected() == 0 {
		return opErr(ErrNotFound, principalType+" assignment not found")
	}
	if err := s.bumpPolicyVersion(ctx, tx, t, ActionAssignmentRemoved); err != nil {
		return err
	}
	if err := s.recordMutation(ctx, tx, t, ActionAssignmentRemoved, "role/"+role.ID, map[string]any{
		"resource_type":  "assignment",
		"resource_id":    role.ID,
		"role":           role.Name,
		"principal_type": principalType,
		"principal_id":   principalID,
	}); err != nil {
		return err
	}
	s.log.Info("authz.assignment.removed", "role_id", role.ID, "principal_type", principalType, "principal_id", principalID)
	return nil
}

// ---------- tx helpers ----------

// getRoleTx resolves a role by lower(name) WITH its computed counts — shared
// by GET and every mutation (so Delete's audit payload carries pre-delete
// counts and Update returns the full row).
func getRoleTx(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, name string) (Role, error) {
	var r Role
	err := tx.QueryRow(ctx, `
		SELECT r.id, r.name, r.description, r.is_system, r.created_at, r.updated_at,
		       (SELECT count(*) FROM authz.role_permissions     rp WHERE rp.tenant_id = r.tenant_id AND rp.role_id = r.id),
		       (SELECT count(*) FROM authz.role_user_assignments  ua WHERE ua.tenant_id = r.tenant_id AND ua.role_id = r.id),
		       (SELECT count(*) FROM authz.role_group_assignments ga WHERE ga.tenant_id = r.tenant_id AND ga.role_id = r.id)
		FROM authz.roles r
		WHERE r.tenant_id = $1 AND lower(r.name) = lower($2)`,
		t.ID, name).
		Scan(&r.ID, &r.Name, &r.Description, &r.IsSystem, &r.CreatedAt, &r.UpdatedAt,
			&r.PermissionCount, &r.UserCount, &r.GroupCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return Role{}, opErr(ErrNotFound, "role not found")
	}
	if err != nil {
		return Role{}, fmt.Errorf("catalog: resolve role: %w", err)
	}
	return r, nil
}

type resolvedPermission struct {
	id   string
	name string
}

// resolvePermission looks up one permission by lower(name) for an addressed
// path segment; unknown ⇒ ErrNotFound (RevokePermission converts to
// ErrUnknownPermission, Grant keeps ErrNotFound — F3 split).
func resolvePermission(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, name string) (resolvedPermission, error) {
	var p resolvedPermission
	err := tx.QueryRow(ctx,
		`SELECT id, name FROM authz.permissions WHERE tenant_id = $1 AND lower(name) = lower($2)`,
		t.ID, name).Scan(&p.id, &p.name)
	if errors.Is(err, pgx.ErrNoRows) {
		return resolvedPermission{}, opErr(ErrNotFound, "unknown permission: "+name)
	}
	if err != nil {
		return resolvedPermission{}, fmt.Errorf("catalog: resolve permission: %w", err)
	}
	return p, nil
}

// lookupPermissions resolves many names in one query (create payload). The
// returned map is keyed by lower(name) → permission id.
func (s *Store) lookupPermissions(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, names []string) (map[string]string, error) {
	out := map[string]string{}
	if len(names) == 0 {
		return out, nil
	}
	lowered := make([]string, len(names))
	for i, n := range names {
		lowered[i] = strings.ToLower(n)
	}
	rows, err := tx.Query(ctx,
		`SELECT lower(name), id FROM authz.permissions WHERE tenant_id = $1 AND lower(name) = ANY($2)`,
		t.ID, lowered)
	if err != nil {
		return nil, fmt.Errorf("catalog: lookup permissions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, id string
		if err := rows.Scan(&name, &id); err != nil {
			return nil, fmt.Errorf("catalog: scan permission lookup: %w", err)
		}
		out[name] = id
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: lookup permissions rows: %w", err)
	}
	return out, nil
}

// bumpPolicyVersion implements `036a` §3.4 verbatim: a self-healing INSERT
// (absent row ⇒ seed at 1) then one monotonic UPDATE — always inside the
// caller's mutation tx, so no bump is ever lost (I6: two concurrent creates
// yield two distinct consecutive versions).
func (s *Store) bumpPolicyVersion(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, reason string) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO authz.policy_state (tenant_id, region, version, reason)
		VALUES ($1, $2, 1, $3)
		ON CONFLICT (tenant_id) DO NOTHING`,
		t.ID, t.Region, reason); err != nil {
		return fmt.Errorf("catalog: seed policy_state: %w", err)
	}
	var v int64
	if err := tx.QueryRow(ctx, `
		UPDATE authz.policy_state SET version = version + 1, bumped_at = now(), reason = $2
		WHERE tenant_id = $1
		RETURNING version`,
		t.ID, reason).Scan(&v); err != nil {
		return fmt.Errorf("catalog: bump policy_version: %w", err)
	}
	return nil
}

// recordMutation writes the append-only audit row on the caller's tx
// (`036a` §3.7): metadata-only payload, actor = the PEP-seeded principal when
// the request ran through a gated route (036e §3.6 — the 036c Q8 deferral
// landed in M3.5), else "admin" (CLI, seeds, non-gated flows), corr/op ids
// from the request context. Subject is omitted (audit-only, SD4) —
// audit_store maps Entity into the subject column. No outbox in M3.1 (SD3).
func (s *Store) recordMutation(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, action, entity string, payload map[string]any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("catalog: marshal audit payload: %w", err)
	}
	eventID, err := ids.New()
	if err != nil {
		return fmt.Errorf("catalog: new audit event id: %w", err)
	}
	actor := "admin" // CLI, seeds, and non-gated flows keep today's behavior
	if p, ok := gwycontract.PrincipalFrom(ctx); ok && p.Subject != "" {
		actor = p.Subject
	}
	return s.audit.RecordAudit(ctx, tx, auditcontract.Entry{
		EventID:  eventID,
		Action:   action,
		Entity:   entity,
		Actor:    actor,
		Source:   "authz.catalog",
		CorrID:   gwycontract.RequestID(ctx),
		OpID:     gwycontract.OpID(ctx),
		TenantID: t.ID,
		Region:   t.Region,
		Payload:  body,
	})
}

// ---------- validation (U1/U2) ----------

func validateName(name string) error {
	if !nameRe.MatchString(name) {
		return opErrField(ErrInvalid, "name",
			"must be 1-64 chars, start with a letter or digit, and contain only letters, digits, '.', '_' or '-'")
	}
	return nil
}

func validateDescription(desc string) error {
	if len(desc) > maxDescription {
		return opErrField(ErrInvalid, "description", "must be at most 512 characters")
	}
	return nil
}

// dedupeLower collapses duplicate permission names case-insensitively (set
// semantics — §3.6 edge table), preserving first-seen casing.
func dedupeLower(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, n := range in {
		k := strings.ToLower(n)
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, n)
	}
	return out
}

// isUniqueViolation reports a pg unique_violation (23505) — the race-safe
// conflict signal for UPDATEs, which cannot use ON CONFLICT (build decision:
// INSERTs use ON CONFLICT DO NOTHING per F1; the rename UPDATE catches 23505).
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
