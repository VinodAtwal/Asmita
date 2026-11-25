//go:build integration

package webauthn

// 032ec §12 I9–I11: the credential label (000013) and the remove path, proved
// at the store level — B5's rename/remove are only reachable over HTTP in
// subdomain mode (path mode derives no RP ID, so the handler never offers the
// forms), while the store is the authority either way.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

// countAction counts audit rows for one action in the env's tenant.
func (e *waEnv) countAction(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := e.owner.QueryRow(context.Background(),
		`SELECT count(*) FROM audit.audit_log WHERE tenant_id = $1 AND action = $2`,
		e.tenant.ID, action).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", action, err)
	}
	return n
}

// labelOf reads one credential's label through the read model B5 renders.
func (e *waEnv) labelOf(t *testing.T, subject, id string) string {
	t.Helper()
	rows, err := e.store.ListCredentials(context.Background(), e.tenant, subject)
	if err != nil {
		t.Fatalf("ListCredentials: %v", err)
	}
	for _, r := range rows {
		if r.ID == id {
			return r.Label
		}
	}
	t.Fatalf("credential %s absent from ListCredentials(%s)", id, subject)
	return ""
}

// I9 — a saved credential starts with the empty label (it renders its AAGUID
// name), rename sets it, and an over-long label is refused without truncating.
func TestRenameCredentialSetsLabel(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	rpID := e.tenant.ID + ".id.example.com"

	id, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", sampleCredential([]byte("label-cred")), 0)
	if err != nil {
		t.Fatalf("SaveCredential: %v", err)
	}
	if got := e.labelOf(t, "alice", id); got != "" {
		t.Fatalf("a new credential label = %q, want the empty default", got)
	}

	existed, err := e.store.RenameCredential(ctx, e.tenant, "alice", id, "  Work laptop  ")
	if err != nil {
		t.Fatalf("RenameCredential: %v", err)
	}
	if !existed {
		t.Fatal("RenameCredential reported an absent row")
	}
	if got := e.labelOf(t, "alice", id); got != "Work laptop" {
		t.Fatalf("label = %q, want the trimmed value", got)
	}
	if n := e.countAction(t, "authn.webauthn.renamed"); n != 1 {
		t.Fatalf("renamed audit rows = %d, want 1", n)
	}

	tooLong := strings.Repeat("x", LabelMaxRunes+1)
	if _, err := e.store.RenameCredential(ctx, e.tenant, "alice", id, tooLong); !errors.Is(err, ErrLabelTooLong) {
		t.Fatalf("over-long label error = %v, want ErrLabelTooLong", err)
	}
	if got := e.labelOf(t, "alice", id); got != "Work laptop" {
		t.Fatalf("label = %q after a refused rename, want the previous value", got)
	}
	if n := e.countAction(t, "authn.webauthn.renamed"); n != 1 {
		t.Fatalf("renamed audit rows = %d after a refused rename, want 1", n)
	}
}

// I10 — rename is scoped to the subject: another subject's id answers
// (false, nil) and changes nothing.
func TestRenameCredentialIsSubjectScoped(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	rpID := e.tenant.ID + ".id.example.com"

	id, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", sampleCredential([]byte("scoped-cred")), 0)
	if err != nil {
		t.Fatalf("SaveCredential: %v", err)
	}

	existed, err := e.store.RenameCredential(ctx, e.tenant, "bob", id, "Stolen")
	if err != nil {
		t.Fatalf("RenameCredential(other subject): %v", err)
	}
	if existed {
		t.Fatal("rename must not reach another subject's credential")
	}
	if got := e.labelOf(t, "alice", id); got != "" {
		t.Fatalf("alice's label = %q, want untouched", got)
	}
	if n := e.countAction(t, "authn.webauthn.renamed"); n != 0 {
		t.Fatalf("renamed audit rows = %d, want 0", n)
	}
}

// I11 — remove deletes the row, reports the remaining count, audits once, and
// is idempotent; a foreign tenant sees nothing (RLS).
func TestRemoveCredentialReportsRemaining(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	rpID := e.tenant.ID + ".id.example.com"

	keep, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", sampleCredential([]byte("keep-cred")), 0)
	if err != nil {
		t.Fatalf("SaveCredential keep: %v", err)
	}
	drop, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", sampleCredential([]byte("drop-cred")), 0)
	if err != nil {
		t.Fatalf("SaveCredential drop: %v", err)
	}

	existed, remaining, err := e.store.RemoveCredential(ctx, e.tenant, rpID, "alice", drop)
	if err != nil {
		t.Fatalf("RemoveCredential: %v", err)
	}
	if !existed {
		t.Fatal("RemoveCredential reported an absent row")
	}
	if remaining != 1 {
		t.Fatalf("remaining = %d, want 1", remaining)
	}
	if n := e.countAction(t, "authn.webauthn.removed"); n != 1 {
		t.Fatalf("removed audit rows = %d, want 1", n)
	}

	// Idempotent: the second call finds nothing and writes no second row.
	existed, remaining, err = e.store.RemoveCredential(ctx, e.tenant, rpID, "alice", drop)
	if err != nil {
		t.Fatalf("RemoveCredential again: %v", err)
	}
	if existed {
		t.Fatal("a repeated remove must report the row as absent")
	}
	if remaining != 1 {
		t.Fatalf("remaining = %d after a repeated remove, want 1", remaining)
	}
	if n := e.countAction(t, "authn.webauthn.removed"); n != 1 {
		t.Fatalf("removed audit rows = %d after a repeated remove, want 1", n)
	}

	// RLS: another tenant's session cannot delete this tenant's row.
	foreign := tenancy.Tenant{ID: uuid.NewString(), Region: e.tenant.Region}
	existed, remaining, err = e.store.RemoveCredential(ctx, foreign, rpID, "alice", keep)
	if err != nil {
		t.Fatalf("RemoveCredential(foreign tenant): %v", err)
	}
	if existed || remaining != 0 {
		t.Fatalf("foreign tenant remove = (%v, %d), want (false, 0)", existed, remaining)
	}
	if n, err := e.store.CountCredentials(ctx, e.tenant, "alice"); err != nil || n != 1 {
		t.Fatalf("CountCredentials = (%d, %v) after a denied remove, want (1, nil)", n, err)
	}
	if n := e.countAction(t, "authn.webauthn.removed"); n != 1 {
		t.Fatalf("removed audit rows = %d after a denied remove, want 1", n)
	}
}
