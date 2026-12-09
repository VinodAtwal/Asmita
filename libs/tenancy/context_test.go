package tenancy

import (
	"context"
	"testing"
)

func TestTenantRoundTrip(t *testing.T) {
	want := Tenant{ID: "t-1", Region: "eu-1"}
	got, ok := TenantFrom(WithTenant(context.Background(), want))
	if !ok {
		t.Fatal("TenantFrom on a carrier ctx ⇒ ok=false, want true")
	}
	if got != want {
		t.Fatalf("TenantFrom = %+v, want %+v", got, want)
	}
}

func TestTenantFromBareContext(t *testing.T) {
	if _, ok := TenantFrom(context.Background()); ok {
		t.Fatal("TenantFrom on a bare ctx ⇒ ok=true, want false (deny-closed)")
	}
}

func TestTenantFromOuterCarrierWins(t *testing.T) {
	outer := WithTenant(context.Background(), Tenant{ID: "outer", Region: "r"})
	inner := WithTenant(outer, Tenant{ID: "inner", Region: "r"})
	got, ok := TenantFrom(inner)
	if !ok {
		t.Fatal("TenantFrom ⇒ ok=false, want true")
	}
	if got.ID != "inner" {
		t.Fatalf("TenantFrom = %q, want the innermost carrier %q", got.ID, "inner")
	}
}
