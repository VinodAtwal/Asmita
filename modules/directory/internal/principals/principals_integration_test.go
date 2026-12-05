//go:build integration

package principals

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
)

func seamDSN(t *testing.T) string {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	if d := os.Getenv("DATABASE_URL"); d != "" {
		return d
	}
	return "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
}

func seedSeamTenant(t *testing.T, pool *pgxpool.Pool, id, region string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		"INSERT INTO directory.tenants (id, name, region, slug) VALUES ($1,$2,$3,$4)",
		id, "Tenant "+id, region, "t-"+strings.ReplaceAll(id, "-", "")); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
}

func seedSeamUser(t *testing.T, pool *pgxpool.Pool, tenantID, region, status string) string {
	t.Helper()
	id, err := ids.New()
	if err != nil {
		t.Fatalf("ids.New: %v", err)
	}
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO directory.users (id, tenant_id, region, email, name, status)
		VALUES ($1,$2,$3,$4,'Test User',$5)`,
		id, tenantID, region, "user-"+id+"@example.com", status); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	return id
}

func seedSeamGroup(t *testing.T, pool *pgxpool.Pool, tenantID, region, status string) string {
	t.Helper()
	id, err := ids.New()
	if err != nil {
		t.Fatalf("ids.New: %v", err)
	}
	if _, err := pool.Exec(context.Background(),
		"INSERT INTO directory.groups (id, tenant_id, region, name, status) VALUES ($1,$2,$3,$4,$5)",
		id, tenantID, region, "group-"+id, status); err != nil {
		t.Fatalf("seed group: %v", err)
	}
	return id
}

// newSeamPools opens the system pool (seeding, RLS-bypassing) and the tenant
// pool (the seam's RLS-scoped path), plus two throwaway tenants with cleanup.
func newSeamPools(t *testing.T) (sys, tenantPool *pgxpool.Pool, t1, t2 string) {
	t.Helper()
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, seamDSN(t))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(sys.Close)
	tenantPool, err = tenancy.NewTenantPool(ctx, os.Getenv("TENANT_DATABASE_URL"))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(tenantPool.Close)

	t1, t2 = uuid.NewString(), uuid.NewString()
	seedSeamTenant(t, sys, t1, "r1")
	seedSeamTenant(t, sys, t2, "r1")
	t.Cleanup(func() {
		for _, id := range []string{t1, t2} {
			_, _ = sys.Exec(ctx, "DELETE FROM directory.groups WHERE tenant_id = $1", id)
			_, _ = sys.Exec(ctx, "DELETE FROM directory.users WHERE tenant_id = $1", id)
			_, _ = sys.Exec(ctx, "DELETE FROM directory.tenants WHERE id = $1", id)
		}
	})
	return sys, tenantPool, t1, t2
}

// I16 (`036a` §4): RLS bounds the seam itself — t2's scope never sees t1's
// principals, while t1's scope resolves its own (so a miss is isolation, not
// a broken query).
func TestPrincipalReaderIsTenantScoped(t *testing.T) {
	ctx := context.Background()
	sys, tenantPool, t1, t2 := newSeamPools(t)

	userID := seedSeamUser(t, sys, t1, "r1", "active")
	groupID := seedSeamGroup(t, sys, t1, "r1", "active")

	r := New(tenantPool)

	// t1's own scope resolves both refs (positive control).
	users, err := r.Users(ctx, t1, []string{userID})
	if err != nil {
		t.Fatalf("Users(t1): %v", err)
	}
	if ref, ok := users[userID]; !ok || ref.Name != "Test User" {
		t.Fatalf("Users(t1) = %v, want the active user with its name", users)
	}
	groups, err := r.Groups(ctx, t1, []string{groupID})
	if err != nil {
		t.Fatalf("Groups(t1): %v", err)
	}
	if _, ok := groups[groupID]; !ok {
		t.Fatalf("Groups(t1) = %v, want the active group", groups)
	}

	// t2's scope must not see t1's principals (RLS bounds the seam).
	users, err = r.Users(ctx, t2, []string{userID})
	if err != nil {
		t.Fatalf("Users(t2): %v", err)
	}
	if _, ok := users[userID]; ok {
		t.Fatalf("Users(t2) leaked t1's user: %v", users)
	}
	groups, err = r.Groups(ctx, t2, []string{groupID})
	if err != nil {
		t.Fatalf("Groups(t2): %v", err)
	}
	if _, ok := groups[groupID]; ok {
		t.Fatalf("Groups(t2) leaked t1's group: %v", groups)
	}
}

// The ACTIVE-only rule of contract.PrincipalReader: unknown OR not active
// (disabled/deleted user, deleted group) are both "missing" — the caller
// maps absence to 404 / Missing:true and cannot distinguish the two.
func TestPrincipalReaderActiveOnly(t *testing.T) {
	ctx := context.Background()
	sys, tenantPool, t1, _ := newSeamPools(t)

	active := seedSeamUser(t, sys, t1, "r1", "active")
	disabled := seedSeamUser(t, sys, t1, "r1", "disabled")
	deleted := seedSeamUser(t, sys, t1, "r1", "deleted")
	groupActive := seedSeamGroup(t, sys, t1, "r1", "active")
	groupDeleted := seedSeamGroup(t, sys, t1, "r1", "deleted")

	r := New(tenantPool)
	users, err := r.Users(ctx, t1, []string{active, disabled, deleted})
	if err != nil {
		t.Fatalf("Users: %v", err)
	}
	if _, ok := users[active]; !ok {
		t.Fatalf("Users = %v, want the active user present", users)
	}
	if _, ok := users[disabled]; ok {
		t.Fatalf("Users = %v, the disabled user must be missing", users)
	}
	if _, ok := users[deleted]; ok {
		t.Fatalf("Users = %v, the deleted user must be missing", users)
	}

	groups, err := r.Groups(ctx, t1, []string{groupActive, groupDeleted})
	if err != nil {
		t.Fatalf("Groups: %v", err)
	}
	if _, ok := groups[groupActive]; !ok {
		t.Fatalf("Groups = %v, want the active group present", groups)
	}
	if _, ok := groups[groupDeleted]; ok {
		t.Fatalf("Groups = %v, the deleted group must be missing", groups)
	}
}

var _ contract.PrincipalReader = (*Reader)(nil)
