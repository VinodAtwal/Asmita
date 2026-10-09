package passwordpolicy

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestDefault(t *testing.T) {
	p := Default()
	if p.MinLength != 15 || p.MaxLength != 64 || !p.DenyList {
		t.Fatalf("Default() = %+v, want {15 64 true}", p)
	}
}

// TestDefaultJSONMatchesMigration pins DefaultJSON to the DEFAULT literal in
// 000004_credentials.up.sql (the migration twin). The literal is hard-coded
// because a //go:embed cannot reach ../migrations and a relative read would
// make this unit test filesystem-dependent (D011 §3.2).
func TestDefaultJSONMatchesMigration(t *testing.T) {
	const migrationLiteral = `{"min_length":15,"max_length":64,"deny_list":true}`
	if got := string(DefaultJSON()); got != migrationLiteral {
		t.Fatalf("DefaultJSON() = %s, want %s", got, migrationLiteral)
	}
}

func TestParse(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		want    Policy
		wantErr bool
	}{
		{name: "empty object is default", raw: `{}`, want: Default()},
		{name: "override min only", raw: `{"min_length":8}`, want: Policy{8, 64, true}},
		{name: "override max only", raw: `{"max_length":128}`, want: Policy{15, 128, true}},
		{name: "override deny off", raw: `{"deny_list":false}`, want: Policy{15, 64, false}},
		{name: "full valid", raw: `{"min_length":20,"max_length":256,"deny_list":false}`, want: Policy{20, 256, false}},
		{name: "unknown key", raw: `{"min_length":15,"hash_algorithm":"argon2id"}`, wantErr: true},
		{name: "min zero", raw: `{"min_length":0}`, wantErr: true},
		{name: "min seven", raw: `{"min_length":7}`, wantErr: true},
		{name: "min sixtyfive", raw: `{"min_length":65}`, wantErr: true},
		{name: "max below min", raw: `{"min_length":20,"max_length":19}`, wantErr: true},
		{name: "max above ceiling", raw: `{"max_length":1025}`, wantErr: true},
		{name: "non-object", raw: `["username"]`, wantErr: true},
		{name: "top-level null", raw: `null`, wantErr: true},
		{name: "min null", raw: `{"min_length":null}`, wantErr: true},
		{name: "deny null", raw: `{"deny_list":null}`, wantErr: true},
		{name: "min wrong type", raw: `{"min_length":"15"}`, wantErr: true},
		{name: "deny wrong type", raw: `{"deny_list":"yes"}`, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(json.RawMessage(tc.raw))
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidPolicy) {
					t.Fatalf("Parse(%s) err = %v, want ErrInvalidPolicy", tc.raw, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse(%s): %v", tc.raw, err)
			}
			if got != tc.want {
				t.Fatalf("Parse(%s) = %+v, want %+v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestValidate(t *testing.T) {
	base := Policy{MinLength: 15, MaxLength: 64, DenyList: true}

	t.Run("too short", func(t *testing.T) {
		if errs := base.Validate([]byte(strings.Repeat("a", 14))); !hasErr(errs, ErrTooShort) {
			t.Fatalf("14 chars: errs = %v, want ErrTooShort", errs)
		}
	})
	t.Run("min boundary passes", func(t *testing.T) {
		if errs := base.Validate([]byte(strings.Repeat("x", 15))); len(errs) != 0 {
			t.Fatalf("15 chars: errs = %v, want none", errs)
		}
	})
	t.Run("too long", func(t *testing.T) {
		if errs := base.Validate([]byte(strings.Repeat("x", 65))); !hasErr(errs, ErrTooLong) {
			t.Fatalf("65 chars: errs = %v, want ErrTooLong", errs)
		}
	})
	t.Run("max boundary passes", func(t *testing.T) {
		if errs := base.Validate([]byte(strings.Repeat("x", 64))); len(errs) != 0 {
			t.Fatalf("64 chars: errs = %v, want none", errs)
		}
	})
	t.Run("counts code points not bytes", func(t *testing.T) {
		p := Policy{MinLength: 8, MaxLength: 64, DenyList: false}
		if errs := p.Validate([]byte(strings.Repeat("é", 7))); !hasErr(errs, ErrTooShort) {
			t.Fatalf("7 code points (14 bytes): errs = %v, want ErrTooShort", errs)
		}
		if errs := p.Validate([]byte(strings.Repeat("é", 8))); len(errs) != 0 {
			t.Fatalf("8 code points (16 bytes): errs = %v, want none", errs)
		}
	})
	t.Run("deny-list off ignores list", func(t *testing.T) {
		p := Policy{MinLength: 8, MaxLength: 64, DenyList: false}
		if errs := p.Validate([]byte("password")); len(errs) != 0 {
			t.Fatalf("deny-list off: errs = %v, want none", errs)
		}
	})
	t.Run("deny-list on whole-match", func(t *testing.T) {
		p := Policy{MinLength: 8, MaxLength: 64, DenyList: true}
		if errs := p.Validate([]byte("password")); !hasErr(errs, ErrOnDenyList) {
			t.Fatalf("deny-list on: errs = %v, want ErrOnDenyList", errs)
		}
	})
	t.Run("deny-list ignores substring of longer password", func(t *testing.T) {
		p := Policy{MinLength: 8, MaxLength: 64, DenyList: true}
		if errs := p.Validate([]byte("password-X7-quokka")); len(errs) != 0 {
			t.Fatalf("substring of longer password: errs = %v, want none", errs)
		}
	})
	t.Run("deny-list skipped below min length", func(t *testing.T) {
		p := Policy{MinLength: 15, MaxLength: 64, DenyList: true}
		// "password" is listed but shorter than MinLength: only ErrTooShort fires.
		errs := p.Validate([]byte("password"))
		if !hasErr(errs, ErrTooShort) || hasErr(errs, ErrOnDenyList) {
			t.Fatalf("errs = %v, want ErrTooShort only", errs)
		}
	})
}

func TestDenyListLoader(t *testing.T) {
	if len(denyList) == 0 {
		t.Fatal("embedded deny-list is empty")
	}
	for entry := range denyList {
		if entry == "" || strings.ContainsAny(entry, "\r\n") {
			t.Fatalf("bad deny-list entry %q", entry)
		}
		if strings.HasPrefix(entry, "#") || strings.HasPrefix(entry, "//") {
			t.Fatalf("comment line leaked into the deny-list: %q", entry)
		}
	}
	// A known top entry ("password") must be present and hit through the API.
	if _, ok := denyList["password"]; !ok {
		t.Fatalf("deny-list missing expected top entry %q", "password")
	}
	p := Policy{MinLength: 8, MaxLength: 64, DenyList: true}
	if !CheckDenyList(p, []byte("password")) {
		t.Fatal("CheckDenyList did not hit a known entry")
	}
}

func hasErr(errs []error, target error) bool {
	for _, e := range errs {
		if errors.Is(e, target) {
			return true
		}
	}
	return false
}
