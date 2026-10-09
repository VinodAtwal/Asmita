//go:build integration

package store

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// These tests need Postgres with the directory schema migrated (make
// test-integration runs the migrations). They skip when DATABASE_URL is unset.

func newPools(t *testing.T) (owner, tenant *pgxpool.Pool, tenantID string) {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
	}
	ctx := context.Background()
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	t.Cleanup(owner.Close)
	tenant, err = tenancy.NewTenantPool(ctx, dsn)
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(tenant.Close)
	tenantID = "ststore-" + uuid.NewString()[:8]
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM directory.memberships WHERE tenant_id = $1`,
			`DELETE FROM directory.groups WHERE tenant_id = $1`,
			`DELETE FROM directory.users WHERE tenant_id = $1`,
		} {
			if _, err := owner.Exec(context.Background(), q, tenantID); err != nil {
				t.Logf("cleanup %q: %v", q, err)
			}
		}
	})
	return owner, tenant, tenantID
}

func mintUUID(t *testing.T) uuid.UUID {
	t.Helper()
	raw, err := ids.New()
	if err != nil {
		t.Fatalf("ids.New: %v", err)
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		t.Fatalf("uuid.Parse: %v", err)
	}
	return id
}

func beginAs(t *testing.T, pool *pgxpool.Pool, tenantID string) pgx.Tx {
	t.Helper()
	tx, err := tenancy.Begin(context.Background(), pool, tenancy.Tenant{ID: tenantID, Region: "r1"})
	if err != nil {
		t.Fatalf("tenancy.Begin: %v", err)
	}
	return tx
}

func TestUserLifecycle(t *testing.T) {
	_, tenant, tid := newPools(t)
	ctx := context.Background()
	s := New()
	uid := mintUUID(t)

	tx := beginAs(t, tenant, tid)
	if err := s.InsertUser(ctx, tx, UserRow{
		ID: uid, TenantID: tid, Region: "r1", Email: "A@B.c", Name: "Ada", Status: "active",
		UserMetadata: []byte(`{}`), AppMetadata: []byte(`{}`),
	}); err != nil {
		t.Fatalf("InsertUser: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	tx = beginAs(t, tenant, tid)
	got, err := s.GetUser(ctx, tx, uid)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if got.Email != "A@B.c" || got.Name != "Ada" {
		t.Errorf("got %+v", got)
	}
	if _, ok, err := s.FindActiveUserByEmail(ctx, tx, "A@B.c"); err != nil || !ok {
		t.Errorf("FindActiveUserByEmail ok=%v err=%v", ok, err)
	}
	users, total, err := s.ListUsers(ctx, tx, 50, 0)
	if err != nil || total < 1 || len(users) < 1 {
		t.Errorf("ListUsers total=%d n=%d err=%v", total, len(users), err)
	}
	newName := "Ada Lovelace"
	updated, err := s.UpdateUser(ctx, tx, uid, UserPatch{Name: &newName})
	if err != nil {
		t.Fatalf("UpdateUser: %v", err)
	}
	if updated.Name != newName || !updated.UpdatedAt.After(updated.CreatedAt) {
		t.Errorf("update=%+v", updated)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	// Cross-tenant read is invisible (RLS => 0 rows => ErrNoRows).
	tx = beginAs(t, tenant, tid+"-other")
	if _, err := s.GetUser(ctx, tx, uid); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("cross-tenant GetUser err=%v, want ErrNoRows", err)
	}
	_ = tx.Rollback(ctx)
}

func TestGroupAndMembership(t *testing.T) {
	_, tenant, tid := newPools(t)
	ctx := context.Background()
	s := New()
	uid, gid := mintUUID(t), mintUUID(t)

	tx := beginAs(t, tenant, tid)
	if err := s.InsertUser(ctx, tx, UserRow{ID: uid, TenantID: tid, Region: "r1",
		Email: "m@b.c", Name: "M", Status: "active", UserMetadata: []byte(`{}`), AppMetadata: []byte(`{}`)}); err != nil {
		t.Fatalf("InsertUser: %v", err)
	}
	if err := s.InsertGroup(ctx, tx, GroupRow{ID: gid, TenantID: tid, Region: "r1", Name: "admins", Status: "active"}); err != nil {
		t.Fatalf("InsertGroup: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	tx = beginAs(t, tenant, tid)
	_, created, err := s.InsertMembership(ctx, tx, tid, "r1", uid, gid)
	if err != nil || !created {
		t.Fatalf("InsertMembership created=%v err=%v", created, err)
	}
	// Idempotent re-add: active row already exists => created=false.
	if _, created, err := s.InsertMembership(ctx, tx, tid, "r1", uid, gid); err != nil || created {
		t.Errorf("re-add created=%v err=%v, want false", created, err)
	}
	members, total, err := s.ListMembers(ctx, tx, gid, 50, 0)
	if err != nil || total != 1 || len(members) != 1 || members[0] != uid {
		t.Errorf("ListMembers total=%d members=%v err=%v", total, members, err)
	}
	changed, err := s.RevokeMembership(ctx, tx, uid, gid)
	if err != nil || !changed {
		t.Fatalf("RevokeMembership changed=%v err=%v", changed, err)
	}
	if changed, err := s.RevokeMembership(ctx, tx, uid, gid); err != nil || changed {
		t.Errorf("second revoke changed=%v err=%v, want false", changed, err)
	}
	// Re-join after revoke is a new active row.
	if _, created, err := s.InsertMembership(ctx, tx, tid, "r1", uid, gid); err != nil || !created {
		t.Errorf("re-join created=%v err=%v, want true", created, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
}
