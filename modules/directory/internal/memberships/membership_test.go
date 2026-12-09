package memberships

import (
	"context"
	"testing"

	"github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// Seam guards (036b §4): malformed id and empty tenant id short-circuit to
// {Active:false}, nil error BEFORE any DB call — proven with a nil pool, so a
// guard that regressed into a query would panic here.

func TestStateGuardsWithoutPool(t *testing.T) {
	r := New(nil) // no pool: reaching the DB would panic
	ctx := context.Background()

	cases := []struct {
		name     string
		tenantID string
		userID   string
	}{
		{"malformed user id", "t-1", "not-a-uuid"},
		{"empty user id", "t-1", ""},
		{"empty tenant id", "", "11111111-1111-4111-8111-111111111111"},
		{"both empty", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st, err := r.State(ctx, c.tenantID, c.userID)
			if err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			want := contract.MembershipState{Active: false, GroupIDs: nil}
			if st.Active || st.GroupIDs != nil {
				t.Fatalf("State = %+v, want %+v", st, want)
			}
		})
	}
}
