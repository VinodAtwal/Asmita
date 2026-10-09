package identifiers

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeUsername(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    string
		wantErr error
	}{
		{name: "trims and lowercases", in: "  Alice  ", want: "alice"},
		{name: "fullwidth folded", in: "Ａlice", want: "alice"},
		{name: "valid three", in: "bob", want: "bob"},
		{name: "empty", in: "", wantErr: ErrInvalidIdentifier},
		{name: "whitespace only", in: "   ", wantErr: ErrInvalidIdentifier},
		{name: "too short", in: "a", wantErr: ErrTooShort},
		{name: "too long", in: "a" + strings.Repeat("b", 64), wantErr: ErrTooLong},
		{name: "64 four-byte runes trip byte bound", in: strings.Repeat("𠀀", 64), wantErr: ErrTooLong},
		{name: "emoji-only fails precis bidi rule", in: "😀😀😀", wantErr: ErrInvalidIdentifier},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeUsername(tc.in)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("NormalizeUsername(%q) err = %v, want %v", tc.in, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeUsername(%q): %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("NormalizeUsername(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestNormalizeEmail(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    string
		wantErr error
	}{
		{name: "trims and lowercases", in: " Alice@Example.COM ", want: "alice@example.com"},
		{name: "plain", in: "alice@example.com", want: "alice@example.com"},
		{name: "display name", in: "Alice <alice@example.com>", wantErr: ErrInvalidIdentifier},
		{name: "internal space", in: "ali ce@example.com", wantErr: ErrInvalidIdentifier},
		{name: "no at", in: "alice", wantErr: ErrInvalidIdentifier},
		{name: "empty", in: "", wantErr: ErrInvalidIdentifier},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeEmail(tc.in)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("NormalizeEmail(%q) err = %v, want %v", tc.in, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeEmail(%q): %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("NormalizeEmail(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestNormalizePhone(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    string
		wantErr error
	}{
		{name: "e164", in: "+14155552671", want: "+14155552671"},
		{name: "missing plus", in: "14155552671", wantErr: ErrInvalidIdentifier},
		{name: "letters", in: "+1a", wantErr: ErrInvalidIdentifier},
		{name: "empty", in: "", wantErr: ErrInvalidIdentifier},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizePhone(tc.in)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("NormalizePhone(%q) err = %v, want %v", tc.in, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizePhone(%q): %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("NormalizePhone(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestNormalizeIdentifierDispatch(t *testing.T) {
	if _, err := NormalizeIdentifier("national_id", "x"); !errors.Is(err, ErrInvalidIdentifier) {
		t.Fatalf("unknown type err = %v, want ErrInvalidIdentifier", err)
	}
	got, err := NormalizeIdentifier("email", "Alice@Example.COM")
	if err != nil || got != "alice@example.com" {
		t.Fatalf("NormalizeIdentifier(email) = %q, %v", got, err)
	}
}

func TestEnabledTypes(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		want    map[string]bool
		wantErr bool
	}{
		{name: "default", raw: `{"enabled_identifier_types":["username"]}`, want: map[string]bool{"username": true}},
		{name: "two types", raw: `{"enabled_identifier_types":["username","email"]}`, want: map[string]bool{"username": true, "email": true}},
		{name: "missing key defaults", raw: `{}`, want: map[string]bool{"username": true}},
		{name: "empty list defaults", raw: `{"enabled_identifier_types":[]}`, want: map[string]bool{"username": true}},
		{name: "unknown type", raw: `{"enabled_identifier_types":["national_id"]}`, wantErr: true},
		{name: "non-object", raw: `["username"]`, wantErr: true},
		{name: "top-level null", raw: `null`, wantErr: true},
		{name: "wrong value type", raw: `{"enabled_identifier_types":"username"}`, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := EnabledTypes([]byte(tc.raw))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("EnabledTypes(%s) = %v, want error", tc.raw, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("EnabledTypes(%s): %v", tc.raw, err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("EnabledTypes(%s) = %v, want %v", tc.raw, got, tc.want)
			}
			for k := range tc.want {
				if !got[k] {
					t.Fatalf("EnabledTypes(%s) = %v, want %v", tc.raw, got, tc.want)
				}
			}
		})
	}
}
