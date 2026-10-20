package webauthn

import (
	"errors"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
)

// 026a §8 #1: NewDeriver rejects a base with scheme/port/path/userinfo.
func TestNewDeriverRejectsMalformedBase(t *testing.T) {
	tests := []struct {
		name string
		base string
	}{
		{"path", "https://id.example.com/tenant"},
		{"userinfo", "https://user@id.example.com"},
		{"query", "https://id.example.com?a=b"},
		{"fragment", "https://id.example.com#frag"},
		{"empty host", "https://"},
		{"http without insecure", "http://id.example.com"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewDeriver("subdomain", tc.base, "", false); err == nil {
				t.Fatalf("NewDeriver(%q) = nil error, want rejection", tc.base)
			}
		})
	}
}

func TestNewDeriverRejectsUnknownMode(t *testing.T) {
	if _, err := NewDeriver("weird", "https://id.example.com", "", false); err == nil {
		t.Fatal("unknown mode accepted")
	}
}

// 026a §8 #2/#3/#4: derivation in subdomain/path/localhost modes.
func TestDerive(t *testing.T) {
	tests := []struct {
		name     string
		mode     string
		base     string
		devRPID  string
		insecure bool
		slug     string
		wantRPID string
		wantOrig string
		wantErr  error
		enabled  bool
	}{
		{
			name: "subdomain", mode: "subdomain", base: "https://id.example.com",
			slug: "acme", wantRPID: "acme.id.example.com", wantOrig: "https://acme.id.example.com", enabled: true,
		},
		{
			name: "path denies", mode: "path", base: "https://id.example.com",
			slug: "acme", wantErr: ErrWebAuthnDisabled, enabled: false,
		},
		{
			name: "localhost base has no registrable suffix", mode: "subdomain", base: "https://localhost",
			slug: "acme", wantErr: ErrWebAuthnDisabled, enabled: false,
		},
		{
			name: "dev override localhost", mode: "path", base: "http://localhost:8080",
			devRPID: "localhost", insecure: true, slug: "acme",
			wantRPID: "localhost", wantOrig: "http://localhost:8080", enabled: true,
		},
		{
			name: "dev override ignored when secure", mode: "path", base: "https://id.example.com",
			devRPID: "localhost", insecure: false, slug: "acme",
			wantErr: ErrWebAuthnDisabled, enabled: false,
		},
		{
			name: "mixed-case slug lowercased", mode: "subdomain", base: "https://id.example.com",
			slug: "AcMe", wantRPID: "acme.id.example.com", wantOrig: "https://acme.id.example.com", enabled: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d, err := NewDeriver(tc.mode, tc.base, tc.devRPID, tc.insecure)
			if err != nil {
				t.Fatalf("NewDeriver: %v", err)
			}
			if got := d.Enabled(); got != tc.enabled {
				t.Errorf("Enabled() = %v, want %v", got, tc.enabled)
			}
			scope, err := d.Derive(tc.slug)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Derive(%q) err = %v, want %v", tc.slug, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Derive(%q): %v", tc.slug, err)
			}
			if scope.RPID != tc.wantRPID {
				t.Errorf("RPID = %q, want %q", scope.RPID, tc.wantRPID)
			}
			if scope.Origin != tc.wantOrig {
				t.Errorf("Origin = %q, want %q", scope.Origin, tc.wantOrig)
			}
		})
	}
}

// 026a §8 #7: an invalid slug is rejected.
func TestDeriveRejectsInvalidSlug(t *testing.T) {
	d, err := NewDeriver("subdomain", "https://id.example.com", "", false)
	if err != nil {
		t.Fatalf("NewDeriver: %v", err)
	}
	for _, slug := range []string{"", "-bad", "bad-", "has space", "a..b", "über"} {
		if _, err := d.Derive(slug); err == nil {
			t.Errorf("Derive(%q) = nil error, want rejection", slug)
		}
	}
}

// 026a §8 #10: a derived RP ID with a bad label is rejected as ErrInvalidRPID.
func TestDeriveRejectsInvalidRPID(t *testing.T) {
	d, err := NewDeriver("subdomain", "https://-bad.example.com", "", false)
	if err != nil {
		t.Fatalf("NewDeriver: %v", err)
	}
	if _, err := d.Derive("acme"); !errors.Is(err, ErrInvalidRPID) {
		t.Fatalf("Derive err = %v, want ErrInvalidRPID", err)
	}
}

// 026a §8 #8/#9: memoisation per scope and per-tenant origin list isolation.
func TestManagerForIsolatesScopes(t *testing.T) {
	m := NewManager()
	a := Scope{Slug: "a", RPID: "a.id.example.com", Origin: "https://a.id.example.com", Name: "a.id.example.com"}
	b := Scope{Slug: "b", RPID: "b.id.example.com", Origin: "https://b.id.example.com", Name: "b.id.example.com"}

	waA1, err := m.For(a, tenantconfig.Effective{})
	if err != nil {
		t.Fatalf("For(a): %v", err)
	}
	waA2, err := m.For(a, tenantconfig.Effective{})
	if err != nil {
		t.Fatalf("For(a) again: %v", err)
	}
	if waA1 != waA2 {
		t.Error("For(same scope) returned distinct instances; want memoised")
	}
	waB, err := m.For(b, tenantconfig.Effective{})
	if err != nil {
		t.Fatalf("For(b): %v", err)
	}
	if waA1 == waB {
		t.Error("For(distinct scopes) returned the same instance")
	}
	if origins := waA1.Config.RPOrigins; len(origins) != 1 || origins[0] != a.Origin {
		t.Errorf("RPOrigins = %v, want [%s]", origins, a.Origin)
	}
	if rpID := waA1.Config.RPID; rpID != a.RPID {
		t.Errorf("RPID = %q, want %q", rpID, a.RPID)
	}
}

// 026a §8 #11: concurrent For on the same scope builds once, race-free.
func TestManagerForConcurrent(t *testing.T) {
	m := NewManager()
	scope := Scope{Slug: "a", RPID: "a.id.example.com", Origin: "https://a.id.example.com", Name: "a"}
	const n = 16
	results := make(chan *webauthn.WebAuthn, n)
	errs := make(chan error, n)
	for range n {
		go func() {
			wa, err := m.For(scope, tenantconfig.Effective{})
			results <- wa
			errs <- err
		}()
	}
	first := <-results
	if err := <-errs; err != nil {
		t.Fatalf("For: %v", err)
	}
	for range n - 1 {
		if err := <-errs; err != nil {
			t.Fatalf("For: %v", err)
		}
		if wa := <-results; wa != first {
			t.Fatal("concurrent For built more than one instance")
		}
	}
}
