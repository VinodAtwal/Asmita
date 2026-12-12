package authz_test

import (
	"context"
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/modules/authz"
)

// EnsureUserAssignment validates its inputs before touching any dependency
// (036c §3.9; implementation-critic F6 — fail fast like authn.NewPrincipalResolver,
// never a nil-pointer panic inside the tx path).
func TestEnsureUserAssignmentValidatesBeforeTouchingDeps(t *testing.T) {
	err := authz.EnsureUserAssignment(context.Background(),
		authz.AdminConfig{}, authz.AdminDeps{}, "tenant-admin", "subject-1")
	if err == nil || !strings.Contains(err.Error(), "tenant is required") {
		t.Fatalf("empty tenant: err = %v, want tenant-is-required", err)
	}

	err = authz.EnsureUserAssignment(context.Background(),
		authz.AdminConfig{TenantID: "t1"}, authz.AdminDeps{}, "tenant-admin", "subject-1")
	if err == nil || !strings.Contains(err.Error(), "needs TenantPool") {
		t.Fatalf("nil deps: err = %v, want needs-TenantPool", err)
	}
}
