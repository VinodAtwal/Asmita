//go:build integration

package memberships

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

// Real-seam SQL proofs (036b §4): the one-query MembershipReader against
// live directory rows — no fake, no PDP.

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func TestStateAgainstRealRows(t *testing.T) {
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	dsn := envOr("DATABASE_URL", "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable")
	ctx := context.Background()

	sys, err := tenancy.NewSystemPool(ctx, envOr("SYSTEM_DATABASE_URL", dsn))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(sys.Close)
	tenant, err := tenancy.NewTenantPool(ctx, envOr("TENANT_DATABASE_URL", dsn))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(tenant.Close)

	tA, tB := uuid.NewString(), uuid.NewString()
	region := "r1"
	cleanup := func() {
		for _, id := range []string{tA, tB} {
			for _, table := range []string{"memberships", "groups", "users"} {
				if _, err := sys.Exec(ctx, `DELETE FROM directory.`+table+` WHERE tenant_id = $1`, id); err != nil {
					t.Errorf("cleanup %s: %v", table, err)
				}
			}
		}
	}
	cleanup()
	t.Cleanup(cleanup)

	// Seed: tA has an active user (2 active + 1 revoked membership) and a
	// disabled user that STILL holds an active membership row (the contract
	// invariant: GroupIDs empty when !Active). tB has one active user for the
	// cross-tenant control.
	activeUser := uuid.NewString()
	disabledUser := uuid.NewString()
	otherTenantUser := uuid.NewString()
	g1, g2, g3 := uuid.NewString(), uuid.NewString(), uuid.NewString()

	seedUser := func(id, tenantID, email, status string) {
		t.Helper()
		if _, err := sys.Exec(ctx,
			`INSERT INTO directory.users (id, tenant_id, region, email, name, status)
			 VALUES ($1, $2, $3, $4, $5, $6)`, id, tenantID, region, email, "Test User", status); err != nil {
			t.Fatalf("seed user: %v", err)
		}
	}
	seedGroup := func(id, tenantID, name, status string) {
		t.Helper()
		if _, err := sys.Exec(ctx,
			`INSERT INTO directory.groups (id, tenant_id, region, name, status)
			 VALUES ($1, $2, $3, $4, $5)`, id, tenantID, region, name, status); err != nil {
			t.Fatalf("seed group: %v", err)
		}
	}
	seedMembership := func(id, tenantID, userID, groupID, status string) {
		t.Helper()
		if _, err := sys.Exec(ctx,
			`INSERT INTO directory.memberships (id, tenant_id, region, user_id, group_id, status)
			 VALUES ($1, $2, $3, $4, $5, $6)`, id, tenantID, region, userID, groupID, status); err != nil {
			t.Fatalf("seed membership: %v", err)
		}
	}

	seedUser(activeUser, tA, "active-"+activeUser+"@example.test", "active")
	seedUser(disabledUser, tA, "disabled-"+disabledUser+"@example.test", "disabled")
	seedUser(otherTenantUser, tB, "other-"+otherTenantUser+"@example.test", "active")
	seedGroup(g1, tA, "platform", "active")
	seedGroup(g2, tA, "ops", "active")
	seedGroup(g3, tA, "legacy", "active")
	// Tombstoned group with a STILL-ACTIVE membership (036b §3.4 F2=a: group
	// delete does not touch memberships — the seam must exclude it anyway).
	g4 := uuid.NewString()
	seedGroup(g4, tA, "tombstoned", "deleted")
	seedGroup(uuid.NewString(), tB, "b-group", "active")
	seedMembership(uuid.NewString(), tA, activeUser, g1, "active")
	seedMembership(uuid.NewString(), tA, activeUser, g2, "active")
	seedMembership(uuid.NewString(), tA, activeUser, g3, "revoked")
	seedMembership(uuid.NewString(), tA, activeUser, g4, "active")   // active row on a deleted group
	seedMembership(uuid.NewString(), tA, disabledUser, g1, "active") // active row on a disabled user

	r := New(tenant)

	t.Run("active user has only active groups", func(t *testing.T) {
		st, err := r.State(ctx, tA, activeUser)
		if err != nil {
			t.Fatalf("State: %v", err)
		}
		if !st.Active {
			t.Fatalf("Active = false, want true")
		}
		got := slices.Clone(st.GroupIDs)
		slices.Sort(got)
		want := []string{g1, g2}
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("GroupIDs = %v, want %v (revoked g3 and deleted-group g4 excluded)", got, want)
		}
	})

	t.Run("membership on a deleted group is excluded", func(t *testing.T) {
		// The membership row for g4 is active, but the group is tombstoned —
		// the seam must not hand its id to the PDP (036b §3.4 F2=a).
		st, err := r.State(ctx, tA, activeUser)
		if err != nil {
			t.Fatalf("State: %v", err)
		}
		if slices.Contains(st.GroupIDs, g4) {
			t.Fatalf("GroupIDs = %v contains the deleted group %s", st.GroupIDs, g4)
		}
	})

	t.Run("disabled user denies with empty groups", func(t *testing.T) {
		st, err := r.State(ctx, tA, disabledUser)
		if err != nil {
			t.Fatalf("State: %v", err)
		}
		if st.Active || st.GroupIDs != nil {
			t.Fatalf("State = %+v, want {Active:false, GroupIDs:nil} (contract invariant)", st)
		}
	})

	t.Run("unknown id denies", func(t *testing.T) {
		st, err := r.State(ctx, tA, uuid.NewString())
		if err != nil {
			t.Fatalf("State: %v", err)
		}
		if st.Active || st.GroupIDs != nil {
			t.Fatalf("State = %+v, want {Active:false, GroupIDs:nil}", st)
		}
	})

	t.Run("cross-tenant user denies while existing in its own tenant", func(t *testing.T) {
		// Control: the user exists and is active under ITS tenant…
		st, err := r.State(ctx, tB, otherTenantUser)
		if err != nil {
			t.Fatalf("State (own tenant): %v", err)
		}
		if !st.Active {
			t.Fatalf("State (own tenant) = %+v, want active", st)
		}
		// …but resolving it under tA must deny (RLS + explicit tenant_id).
		st, err = r.State(ctx, tA, otherTenantUser)
		if err != nil {
			t.Fatalf("State (cross tenant): %v", err)
		}
		if st.Active || st.GroupIDs != nil {
			t.Fatalf("cross-tenant State = %+v, want {Active:false, GroupIDs:nil}", st)
		}
	})

	t.Run("empty tenant id denies without panic", func(t *testing.T) {
		st, err := r.State(ctx, "", activeUser)
		if err != nil {
			t.Fatalf("State: %v", err)
		}
		if st.Active || st.GroupIDs != nil {
			t.Fatalf("State = %+v, want {Active:false, GroupIDs:nil}", st)
		}
	})
}
