package catalog

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

// U1 (`036a` §4): name boundary rows 64 ✓ / 65 ✗ and charset; description
// boundary rows 512 ✓ / 513 ✗ — both as ErrInvalid with their field set.
func TestValidateNameAndDescription(t *testing.T) {
	if err := validateName(strings.Repeat("a", 64)); err != nil {
		t.Errorf("64-char name: err = %v, want nil", err)
	}
	if err := validateName(strings.Repeat("a", 65)); !errors.Is(err, ErrInvalid) {
		t.Errorf("65-char name: err = %v, want ErrInvalid", err)
	} else if op := opErrorOf(t, err); op.Field != "name" {
		t.Errorf("65-char name field = %q, want name", op.Field)
	}
	if err := validateName(""); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty name: err = %v, want ErrInvalid", err)
	}
	for _, bad := range []string{"-lead", ".lead", "has space", "eng/lead", "eng lead", "näme"} {
		if err := validateName(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("validateName(%q) = %v, want ErrInvalid", bad, err)
		}
	}
	for _, good := range []string{"admin", "engineering-lead", "eng.lead_1-2", "A9"} {
		if err := validateName(good); err != nil {
			t.Errorf("validateName(%q) = %v, want nil", good, err)
		}
	}

	if err := validateDescription(strings.Repeat("d", 512)); err != nil {
		t.Errorf("512-char description: err = %v, want nil", err)
	}
	err := validateDescription(strings.Repeat("d", 513))
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("513-char description: err = %v, want ErrInvalid", err)
	}
	if op := opErrorOf(t, err); op.Field != "description" {
		t.Errorf("513-char description field = %q, want description", op.Field)
	}
}

// U2 (`036a` §4): reserved = tenant-admin case-insensitive; admin and
// tenant-admin2 are ordinary names.
func TestIsReserved(t *testing.T) {
	for _, name := range []string{"tenant-admin", "Tenant-Admin", "TENANT-ADMIN"} {
		if !isReserved(name) {
			t.Errorf("isReserved(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"admin", "tenant-admin2", "tenant_admin", "admins"} {
		if isReserved(name) {
			t.Errorf("isReserved(%q) = true, want false", name)
		}
	}
}

// U6 (`036a` §4): the seed spec shape — exactly 25 entries, all is_system,
// every resource equal to the name prefix before the last dot, every
// description non-empty, every name matching ^[a-z_]+\.[a-z]+$, no dupes.
func TestBuiltinPermissionsShape(t *testing.T) {
	if len(BuiltinPermissions) != 25 {
		t.Fatalf("len(BuiltinPermissions) = %d, want 25", len(BuiltinPermissions))
	}
	nameOK := regexp.MustCompile(`^[a-z_]+\.[a-z]+$`).MatchString
	seen := map[string]bool{}
	for _, p := range BuiltinPermissions {
		if !p.IsSystem {
			t.Errorf("%s: is_system = false, want true", p.Name)
		}
		if p.Description == "" {
			t.Errorf("%s: empty description", p.Name)
		}
		if !nameOK(p.Name) {
			t.Errorf("%s: does not match ^[a-z_]+\\.[a-z]+$", p.Name)
		}
		dot := strings.LastIndex(p.Name, ".")
		if dot < 0 || p.Name[:dot] != p.Resource {
			t.Errorf("%s: resource %q is not the prefix before the last dot", p.Name, p.Resource)
		}
		if seen[p.Name] {
			t.Errorf("duplicate spec %s", p.Name)
		}
		seen[p.Name] = true
	}
}

// U7 (`036a` §4): the bump reason constants ARE the seven audit actions —
// one table, not two. §3.4 lists the reasons as the unprefixed shorthand of
// §3.7's action strings; this pins both readings to the shipped values.
func TestActionConstantsAreTheBumpReasons(t *testing.T) {
	got := []string{
		ActionRoleCreate, ActionRoleUpdate, ActionRoleDelete,
		ActionPermissionGranted, ActionPermissionRevoked,
		ActionAssignmentAdded, ActionAssignmentRemoved,
	}
	want := []string{
		"authz.role.create", "authz.role.update", "authz.role.delete",
		"authz.permission.granted", "authz.permission.revoked",
		"authz.assignment.added", "authz.assignment.removed",
	}
	if len(got) != 7 {
		t.Fatalf("got %d action constants, want 7", len(got))
	}
	seen := map[string]bool{}
	for i, g := range got {
		if g != want[i] {
			t.Errorf("action[%d] = %q, want %q", i, g, want[i])
		}
		if !strings.HasPrefix(g, "authz.") {
			t.Errorf("action %q missing the authz. prefix", g)
		}
		if seen[g] {
			t.Errorf("duplicate action %q", g)
		}
		seen[g] = true
	}
}

// opErrorOf extracts the OpError detail/field from a returned error.
func opErrorOf(t *testing.T, err error) *OpError {
	t.Helper()
	var op *OpError
	if !errors.As(err, &op) {
		t.Fatalf("err %v is not an *OpError", err)
	}
	return op
}
