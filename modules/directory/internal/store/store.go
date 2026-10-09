// Package store owns user/group/membership persistence for the directory admin
// API (012 §3.4). It is stateless and purely tx-based: every method runs on the
// caller's transaction, which carries the tenant context (RLS is the gate). It
// never opens its own connection (STRUCTURE rule 3; D008 §3).
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Store is the tx-based user/group/membership persistence surface.
type Store struct{}

func New() *Store { return &Store{} }

// UserRow is one directory.users row.
type UserRow struct {
	ID           uuid.UUID
	TenantID     string
	Region       string
	Email        string
	Name         string
	Status       string
	UserMetadata json.RawMessage
	AppMetadata  json.RawMessage
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// UserPatch carries a partial update; nil = leave unchanged.
type UserPatch struct {
	Name         *string
	Email        *string
	Status       *string
	UserMetadata *json.RawMessage
	AppMetadata  *json.RawMessage
}

const userColumns = "id, tenant_id, region, email, name, status, user_metadata, app_metadata, created_at, updated_at"

func scanUser(row pgx.Row) (UserRow, error) {
	var u UserRow
	err := row.Scan(&u.ID, &u.TenantID, &u.Region, &u.Email, &u.Name, &u.Status,
		&u.UserMetadata, &u.AppMetadata, &u.CreatedAt, &u.UpdatedAt)
	return u, err
}

// InsertUser inserts u (status taken from u.Status) under RLS.
func (s *Store) InsertUser(ctx context.Context, tx pgx.Tx, u UserRow) error {
	status := u.Status
	if status == "" {
		status = "active"
	}
	_, err := tx.Exec(ctx, `INSERT INTO directory.users
		(id, tenant_id, region, email, name, status, user_metadata, app_metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		u.ID, u.TenantID, u.Region, u.Email, u.Name, status, u.UserMetadata, u.AppMetadata)
	return err
}

// GetUser returns the user by id. pgx.ErrNoRows ⇒ the caller maps to 404.
func (s *Store) GetUser(ctx context.Context, tx pgx.Tx, id uuid.UUID) (UserRow, error) {
	return scanUser(tx.QueryRow(ctx, `SELECT `+userColumns+` FROM directory.users WHERE id = $1`, id))
}

// ListUsers returns one page of non-deleted users (created_at DESC) plus the
// total matching rows.
func (s *Store) ListUsers(ctx context.Context, tx pgx.Tx, limit, offset int) ([]UserRow, int, error) {
	var total int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM directory.users WHERE status <> 'deleted'`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := tx.Query(ctx, `SELECT `+userColumns+` FROM directory.users
		WHERE status <> 'deleted' ORDER BY created_at DESC LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []UserRow
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, u)
	}
	return out, total, rows.Err()
}

// UpdateUser applies the non-nil patch fields and always advances updated_at.
// pgx.ErrNoRows ⇒ 404.
func (s *Store) UpdateUser(ctx context.Context, tx pgx.Tx, id uuid.UUID, p UserPatch) (UserRow, error) {
	set := []string{"updated_at = now()"}
	args := []any{id}
	add := func(col string, v any) {
		args = append(args, v)
		set = append(set, fmt.Sprintf("%s = $%d", col, len(args)))
	}
	if p.Name != nil {
		add("name", *p.Name)
	}
	if p.Email != nil {
		add("email", *p.Email)
	}
	if p.Status != nil {
		add("status", *p.Status)
	}
	if p.UserMetadata != nil {
		add("user_metadata", *p.UserMetadata)
	}
	if p.AppMetadata != nil {
		add("app_metadata", *p.AppMetadata)
	}
	q := "UPDATE directory.users SET " + strings.Join(set, ", ") + " WHERE id = $1 RETURNING " + userColumns
	return scanUser(tx.QueryRow(ctx, q, args...))
}

// FindActiveUserByEmail returns the id of a non-deleted user with email.
func (s *Store) FindActiveUserByEmail(ctx context.Context, tx pgx.Tx, email string) (uuid.UUID, bool, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM directory.users WHERE email = $1 AND status <> 'deleted' LIMIT 1`, email).Scan(&id)
	switch {
	case err == nil:
		return id, true, nil
	case errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, false, nil
	default:
		return uuid.Nil, false, err
	}
}

// GroupRow is one directory.groups row.
type GroupRow struct {
	ID          uuid.UUID
	TenantID    string
	Region      string
	Name        string
	Description string
	Status      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// GroupPatch carries a partial update; nil = leave unchanged.
type GroupPatch struct {
	Name        *string
	Description *string
	Status      *string
}

const groupColumns = "id, tenant_id, region, name, description, status, created_at, updated_at"

func scanGroup(row pgx.Row) (GroupRow, error) {
	var g GroupRow
	err := row.Scan(&g.ID, &g.TenantID, &g.Region, &g.Name, &g.Description, &g.Status, &g.CreatedAt, &g.UpdatedAt)
	return g, err
}

// InsertGroup inserts g under RLS.
func (s *Store) InsertGroup(ctx context.Context, tx pgx.Tx, g GroupRow) error {
	status := g.Status
	if status == "" {
		status = "active"
	}
	_, err := tx.Exec(ctx, `INSERT INTO directory.groups
		(id, tenant_id, region, name, description, status)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		g.ID, g.TenantID, g.Region, g.Name, g.Description, status)
	return err
}

// GetGroup returns the group by id. pgx.ErrNoRows ⇒ 404.
func (s *Store) GetGroup(ctx context.Context, tx pgx.Tx, id uuid.UUID) (GroupRow, error) {
	return scanGroup(tx.QueryRow(ctx, `SELECT `+groupColumns+` FROM directory.groups WHERE id = $1`, id))
}

// ListGroups returns one page of non-deleted groups (created_at DESC) plus total.
func (s *Store) ListGroups(ctx context.Context, tx pgx.Tx, limit, offset int) ([]GroupRow, int, error) {
	var total int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM directory.groups WHERE status <> 'deleted'`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := tx.Query(ctx, `SELECT `+groupColumns+` FROM directory.groups
		WHERE status <> 'deleted' ORDER BY created_at DESC LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []GroupRow
	for rows.Next() {
		g, err := scanGroup(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, g)
	}
	return out, total, rows.Err()
}

// UpdateGroup applies the non-nil patch fields and always advances updated_at.
func (s *Store) UpdateGroup(ctx context.Context, tx pgx.Tx, id uuid.UUID, p GroupPatch) (GroupRow, error) {
	set := []string{"updated_at = now()"}
	args := []any{id}
	add := func(col string, v any) {
		args = append(args, v)
		set = append(set, fmt.Sprintf("%s = $%d", col, len(args)))
	}
	if p.Name != nil {
		add("name", *p.Name)
	}
	if p.Description != nil {
		add("description", *p.Description)
	}
	if p.Status != nil {
		add("status", *p.Status)
	}
	q := "UPDATE directory.groups SET " + strings.Join(set, ", ") + " WHERE id = $1 RETURNING " + groupColumns
	return scanGroup(tx.QueryRow(ctx, q, args...))
}

// InsertMembership creates the active (user, group) membership. created=false
// means an active row already existed (idempotent add) and its id is returned.
func (s *Store) InsertMembership(ctx context.Context, tx pgx.Tx, tenantID, region string, userID, groupID uuid.UUID) (uuid.UUID, bool, error) {
	id, err := ids.New()
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("store: mint membership id: %w", err)
	}
	mid, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("store: parse membership id: %w", err)
	}
	var got uuid.UUID
	err = tx.QueryRow(ctx, `INSERT INTO directory.memberships
		(id, tenant_id, region, user_id, group_id, status)
		VALUES ($1, $2, $3, $4, $5, 'active')
		ON CONFLICT (tenant_id, user_id, group_id) WHERE status = 'active' DO NOTHING
		RETURNING id`, mid, tenantID, region, userID, groupID).Scan(&got)
	if err == nil {
		return got, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, err
	}
	err = tx.QueryRow(ctx, `SELECT id FROM directory.memberships
		WHERE user_id = $1 AND group_id = $2 AND status = 'active'`, userID, groupID).Scan(&got)
	if err != nil {
		return uuid.Nil, false, err
	}
	return got, false, nil
}

// RevokeMembership flips the active (user, group) row to revoked. changed=false
// means there was no active row (idempotent revoke).
func (s *Store) RevokeMembership(ctx context.Context, tx pgx.Tx, userID, groupID uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `UPDATE directory.memberships
		SET status = 'revoked', updated_at = now()
		WHERE user_id = $1 AND group_id = $2 AND status = 'active'`, userID, groupID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// ListMembers returns one page of active member user ids for groupID (created_at
// ASC) plus the total active member count.
func (s *Store) ListMembers(ctx context.Context, tx pgx.Tx, groupID uuid.UUID, limit, offset int) ([]uuid.UUID, int, error) {
	var total int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM directory.memberships WHERE group_id = $1 AND status = 'active'`, groupID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := tx.Query(ctx, `SELECT user_id FROM directory.memberships
		WHERE group_id = $1 AND status = 'active' ORDER BY created_at LIMIT $2 OFFSET $3`, groupID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, 0, err
		}
		out = append(out, id)
	}
	return out, total, rows.Err()
}
