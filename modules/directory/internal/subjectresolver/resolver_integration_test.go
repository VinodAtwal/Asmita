//go:build integration

package subjectresolver

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
)

func resolverDSN(t *testing.T) string {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	if d := os.Getenv("DATABASE_URL"); d != "" {
		return d
	}
	return "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
}

func seedTenant(t *testing.T, pool *pgxpool.Pool, id, region string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		"INSERT INTO directory.tenants (id, name, region, slug) VALUES ($1,$2,$3,$4)",
		id, "Tenant "+id, region, "t-"+strings.ReplaceAll(id, "-", "")); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
}

func seedUser(t *testing.T, pool *pgxpool.Pool, tenantID, region, email string, appMeta, userMeta map[string]any) string {
	t.Helper()
	id, err := ids.New()
	if err != nil {
		t.Fatalf("ids.New: %v", err)
	}
	app, _ := json.Marshal(appMeta)
	user, _ := json.Marshal(userMeta)
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO directory.users (id, tenant_id, region, email, name, app_metadata, user_metadata)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		id, tenantID, region, email, "Test User", app, user); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	return id
}

// The canonical email resolves the user; a miss is contract.ErrUserNotFound
// (never an error the caller may treat as "the IdP is broken").
func TestResolveByCanonicalEmail(t *testing.T) {
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, resolverDSN(t))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(sys.Close)
	tenantPool, err := tenancy.NewTenantPool(ctx, os.Getenv("TENANT_DATABASE_URL"))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(tenantPool.Close)

	tenantID := uuid.NewString()
	seedTenant(t, sys, tenantID, "r1")
	t.Cleanup(func() {
		_, _ = sys.Exec(ctx, "DELETE FROM directory.users WHERE tenant_id = $1", tenantID)
		_, _ = sys.Exec(ctx, "DELETE FROM directory.tenants WHERE id = $1", tenantID)
	})
	email := "saml-user@example.com"
	userID := seedUser(t, sys, tenantID, "r1", email, nil, nil)

	r := New(tenantPool)
	subject, err := r.ResolveBySubjectKey(ctx, tenantID, "email", email)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if subject != userID {
		t.Fatalf("subject = %q, want %q", subject, userID)
	}
	if _, err := r.ResolveBySubjectKey(ctx, tenantID, "email", "nobody@example.com"); err == nil {
		t.Fatal("err = nil, want ErrUserNotFound")
	}
}

// A login identifier resolves the user, and the lookup is normalised.
func TestResolveByIdentifier(t *testing.T) {
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, resolverDSN(t))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(sys.Close)
	tenantPool, err := tenancy.NewTenantPool(ctx, os.Getenv("TENANT_DATABASE_URL"))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(tenantPool.Close)

	tenantID := uuid.NewString()
	seedTenant(t, sys, tenantID, "r1")
	t.Cleanup(func() {
		_, _ = sys.Exec(ctx, "DELETE FROM directory.identifiers WHERE tenant_id = $1", tenantID)
		_, _ = sys.Exec(ctx, "DELETE FROM directory.users WHERE tenant_id = $1", tenantID)
		_, _ = sys.Exec(ctx, "DELETE FROM directory.tenants WHERE id = $1", tenantID)
	})
	userID := seedUser(t, sys, tenantID, "r1", "ident-user@example.com", nil, nil)
	if _, err := sys.Exec(ctx, `
		INSERT INTO directory.identifiers (id, tenant_id, region, user_id, type, value, normalized_value)
		VALUES ($1,$2,$3,$4,'email',$5,$6)`,
		uuid.NewString(), tenantID, "r1", userID, "Ident-User@Example.com", "ident-user@example.com"); err != nil {
		t.Fatalf("seed identifier: %v", err)
	}

	r := New(tenantPool)
	// The identifier is matched on its normalised value, so the case of the
	// asserted NameID does not decide the outcome.
	subject, err := r.ResolveBySubjectKey(ctx, tenantID, "email", "IDENT-USER@EXAMPLE.COM")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if subject != userID {
		t.Fatalf("subject = %q, want %q", subject, userID)
	}
}

// An admin-owned app_metadata attribute resolves the user — the shape a
// tenant whose IdP asserts an employee number needs.
func TestResolveByAppAttribute(t *testing.T) {
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, resolverDSN(t))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(sys.Close)
	tenantPool, err := tenancy.NewTenantPool(ctx, os.Getenv("TENANT_DATABASE_URL"))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(tenantPool.Close)

	tenantID := uuid.NewString()
	seedTenant(t, sys, tenantID, "r1")
	t.Cleanup(func() {
		_, _ = sys.Exec(ctx, "DELETE FROM directory.users WHERE tenant_id = $1", tenantID)
		_, _ = sys.Exec(ctx, "DELETE FROM directory.tenants WHERE id = $1", tenantID)
	})
	userID := seedUser(t, sys, tenantID, "r1", "attr-user@example.com",
		map[string]any{"employee_number": "E-42"},
		map[string]any{"employee_number": "E-999"})

	r := New(tenantPool)
	subject, err := r.ResolveBySubjectKey(ctx, tenantID, "employee_number", "E-42")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if subject != userID {
		t.Fatalf("subject = %q, want %q", subject, userID)
	}
}

// The trust rule: the user-editable user_metadata is NEVER searched. A user
// who edits their own metadata to another user's value must not be able to
// claim that identity.
func TestUserMetadataIsNeverSearched(t *testing.T) {
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, resolverDSN(t))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(sys.Close)
	tenantPool, err := tenancy.NewTenantPool(ctx, os.Getenv("TENANT_DATABASE_URL"))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(tenantPool.Close)

	tenantID := uuid.NewString()
	seedTenant(t, sys, tenantID, "r1")
	t.Cleanup(func() {
		_, _ = sys.Exec(ctx, "DELETE FROM directory.users WHERE tenant_id = $1", tenantID)
		_, _ = sys.Exec(ctx, "DELETE FROM directory.tenants WHERE id = $1", tenantID)
	})
	seedUser(t, sys, tenantID, "r1", "editable@example.com",
		map[string]any{"employee_number": "E-1"},
		map[string]any{"employee_number": "E-42"})

	r := New(tenantPool)
	if _, err := r.ResolveBySubjectKey(ctx, tenantID, "employee_number", "E-42"); err == nil {
		t.Fatal("err = nil, want the user-editable metadata to be out of reach")
	}
}

// One tenant's user never resolves through another tenant's scope.
func TestResolveIsTenantScoped(t *testing.T) {
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, resolverDSN(t))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(sys.Close)
	tenantPool, err := tenancy.NewTenantPool(ctx, os.Getenv("TENANT_DATABASE_URL"))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(tenantPool.Close)

	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	seedTenant(t, sys, tenantA, "r1")
	seedTenant(t, sys, tenantB, "r1")
	t.Cleanup(func() {
		for _, id := range []string{tenantA, tenantB} {
			_, _ = sys.Exec(ctx, "DELETE FROM directory.users WHERE tenant_id = $1", id)
			_, _ = sys.Exec(ctx, "DELETE FROM directory.tenants WHERE id = $1", id)
		}
	})
	email := "shared@example.com"
	seedUser(t, sys, tenantA, "r1", email, nil, nil)
	seedUser(t, sys, tenantB, "r1", email, nil, nil)

	r := New(tenantPool)
	a, err := r.ResolveBySubjectKey(ctx, tenantA, "email", email)
	if err != nil {
		t.Fatalf("resolve tenant a: %v", err)
	}
	b, err := r.ResolveBySubjectKey(ctx, tenantB, "email", email)
	if err != nil {
		t.Fatalf("resolve tenant b: %v", err)
	}
	if a == b {
		t.Fatalf("both tenants resolved to the same subject %q", a)
	}
}

var _ contract.UserResolver = (*Resolver)(nil)
