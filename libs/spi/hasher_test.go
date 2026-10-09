package spi

import (
	"strings"
	"testing"
)

// fakeHasher is a self-named stand-in. libs may not import modules
// (STRUCTURE boundary), so the registry is exercised with its own fake only;
// the argon2id-registered assertion lives in modules/directory (D011 §5 test 20).
type fakeHasher struct{ marker string }

func (f *fakeHasher) HashPassword(password []byte) (string, error) {
	return f.marker + ":" + string(password), nil
}

func (f *fakeHasher) VerifyPassword(encoded string, password []byte) (bool, error) {
	return encoded == f.marker+":"+string(password), nil
}

// restoreHasherState keeps registry mutations from leaking across tests.
func restoreHasherState(t *testing.T) {
	t.Helper()
	prevCurrent := hasherCurrent
	hasherMu.Lock()
	prev := map[string]PasswordHasher{}
	for k, v := range hashers {
		prev[k] = v
	}
	hasherMu.Unlock()
	t.Cleanup(func() {
		hasherMu.Lock()
		hashers = prev
		hasherCurrent = prevCurrent
		hasherMu.Unlock()
	})
}

// TestHasherRegistryOverride proves the seam: a replacement implementation
// swaps in via the registry without touching the consumer.
func TestHasherRegistryOverride(t *testing.T) {
	restoreHasherState(t)

	if err := RegisterHasher("alpha", &fakeHasher{marker: "A"}); err != nil {
		t.Fatalf("RegisterHasher(alpha): %v", err)
	}
	if err := RegisterHasher("beta", &fakeHasher{marker: "B"}); err != nil {
		t.Fatalf("RegisterHasher(beta): %v", err)
	}
	if err := SetDefaultHasher("alpha"); err != nil {
		t.Fatalf("SetDefaultHasher(alpha): %v", err)
	}

	h, err := DefaultHasher()
	if err != nil {
		t.Fatalf("DefaultHasher(): %v", err)
	}
	if _, ok := h.(*fakeHasher); !ok {
		t.Fatalf("default hasher type = %T, want *fakeHasher", h)
	}

	if err := SetDefaultHasher("beta"); err != nil {
		t.Fatalf("SetDefaultHasher(beta): %v", err)
	}
	h, err = DefaultHasher()
	if err != nil {
		t.Fatalf("DefaultHasher() after override: %v", err)
	}
	enc, err := h.HashPassword([]byte("pw"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, "B:") {
		t.Fatalf("override not active: hash = %q", enc)
	}
}

func TestHasherRegisterDuplicateFails(t *testing.T) {
	restoreHasherState(t)

	if err := RegisterHasher("dup", &fakeHasher{}); err != nil {
		t.Fatalf("RegisterHasher(dup): %v", err)
	}
	if err := RegisterHasher("dup", &fakeHasher{}); err == nil {
		t.Fatal("duplicate registration must fail")
	}
}

func TestHasherSetDefaultUnregisteredFails(t *testing.T) {
	restoreHasherState(t)

	if err := SetDefaultHasher("missing"); err == nil {
		t.Fatal("SetDefaultHasher on an unregistered name must fail")
	}
}

func TestHasherLookup(t *testing.T) {
	restoreHasherState(t)

	want := &fakeHasher{marker: "L"}
	if err := RegisterHasher("lookup", want); err != nil {
		t.Fatalf("RegisterHasher(lookup): %v", err)
	}
	got, err := LookupHasher("lookup")
	if err != nil {
		t.Fatalf("LookupHasher(lookup): %v", err)
	}
	if got != want {
		t.Fatal("LookupHasher returned the wrong implementation")
	}
	if _, err := LookupHasher("nope"); err == nil {
		t.Fatal("LookupHasher on an unregistered name must fail (deny-closed)")
	}
}

func TestHasherUnregisteredDefaultFails(t *testing.T) {
	restoreHasherState(t)

	hasherMu.Lock()
	hasherCurrent = "missing"
	hasherMu.Unlock()
	if _, err := DefaultHasher(); err == nil {
		t.Fatal("unregistered default must fail loudly")
	}
}
