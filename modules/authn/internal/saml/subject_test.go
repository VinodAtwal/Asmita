package saml

import (
	"context"
	"errors"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// fakeIDPStore serves one IdP configuration.
type fakeIDPStore struct {
	cfg *IDPConfig
	err error
}

func (f fakeIDPStore) Get(context.Context, tenancy.Tenant, string) (*IDPConfig, error) {
	return f.cfg, f.err
}
func (f fakeIDPStore) List(context.Context, tenancy.Tenant) ([]*IDPConfig, error) {
	return []*IDPConfig{f.cfg}, f.err
}
func (f fakeIDPStore) Enabled(context.Context, tenancy.Tenant) (*IDPConfig, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.cfg == nil {
		return nil, ErrNoIDP
	}
	return f.cfg, nil
}
func (f fakeIDPStore) Upsert(context.Context, tenancy.Tenant, *IDPConfig) error { return f.err }

// fakeUsers records the key the resolver was asked for.
type fakeUsers struct {
	subject string
	err     error
	key     string
	value   string
	tenant  string
}

func (f *fakeUsers) ResolveBySubjectKey(_ context.Context, tenantID, key, value string) (string, error) {
	f.tenant, f.key, f.value = tenantID, key, value
	return f.subject, f.err
}

// The tenant's configured name-id attribute decides WHICH directory attribute
// the NameID is matched against — the per-tenant knob a multi-tenant
// deployment needs (one organisation's IdP asserts an email, the next an
// employee number).
func TestDirectorySubjectsUsesTenantNameIDAttribute(t *testing.T) {
	tenant := tenancy.Tenant{ID: "acme", Region: "eu"}
	users := &fakeUsers{subject: "user-1"}
	d := DirectorySubjects{
		Store: fakeIDPStore{cfg: &IDPConfig{NameIDAttribute: "employee_number"}},
		Users: users,
	}
	subject, err := d.ResolveSubject(context.Background(), tenant, "E-42")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if subject != "user-1" {
		t.Fatalf("subject = %q, want user-1", subject)
	}
	if users.key != "employee_number" {
		t.Fatalf("subject key = %q, want employee_number", users.key)
	}
	if users.value != "E-42" {
		t.Fatalf("subject value = %q, want E-42", users.value)
	}
	if users.tenant != "acme" {
		t.Fatalf("tenant = %q, want acme", users.tenant)
	}
}

// A default registration resolves against the canonical email.
func TestDirectorySubjectsDefaultsToEmail(t *testing.T) {
	users := &fakeUsers{subject: "user-2"}
	d := DirectorySubjects{
		Store: fakeIDPStore{cfg: &IDPConfig{}},
		Users: users,
	}
	if _, err := d.ResolveSubject(context.Background(), tenancy.Tenant{ID: "acme"}, "a@b.c"); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if users.key != "email" {
		t.Fatalf("subject key = %q, want email", users.key)
	}
}

// A miss is the unknown-subject error — never a create (D11) and never a
// distinguishable error (no enumeration oracle).
func TestDirectorySubjectsMissIsUnknownSubject(t *testing.T) {
	d := DirectorySubjects{
		Store: fakeIDPStore{cfg: &IDPConfig{NameIDAttribute: "email"}},
		Users: &fakeUsers{err: directorycontract.ErrUserNotFound},
	}
	_, err := d.ResolveSubject(context.Background(), tenancy.Tenant{ID: "acme"}, "nobody@example.com")
	if !errors.Is(err, contract.ErrUnknownSubject) {
		t.Fatalf("err = %v, want ErrUnknownSubject", err)
	}
}

// No directory resolver at all ⇒ the surface stays deny-closed.
func TestDirectorySubjectsWithoutUsersFailsClosed(t *testing.T) {
	d := DirectorySubjects{Store: fakeIDPStore{cfg: &IDPConfig{}}}
	if _, err := d.ResolveSubject(context.Background(), tenancy.Tenant{ID: "acme"}, "a@b.c"); !errors.Is(err, contract.ErrUnknownSubject) {
		t.Fatalf("err = %v, want ErrUnknownSubject", err)
	}
}
