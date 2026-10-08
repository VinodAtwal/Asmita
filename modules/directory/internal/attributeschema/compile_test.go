package attributeschema

import (
	"io"
	"log/slog"
	"strings"
	"testing"
)

func mustCompile(t *testing.T, spec string) *Schema {
	t.Helper()
	return mustCompileHash(t, spec).schema
}

func mustCompileHash(t *testing.T, spec string) (out struct {
	schema *Schema
	hash   string
}) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s, h, err := Compile([]byte(spec), log)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	out.schema, out.hash = s, h
	return out
}

func compileErr(t *testing.T, spec string) error {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	_, _, err := Compile([]byte(spec), log)
	return err
}

func TestCompileMinimalAppliesDefaults(t *testing.T) {
	s := mustCompile(t, `{"attributes":[
		{"name":"alias","bag":"user_metadata","kind":"string","writable_by":"self"}
	]}`)
	if len(s.Attributes) != 1 {
		t.Fatalf("attrs = %d, want 1", len(s.Attributes))
	}
	a := s.Attributes[0]
	if a.Name != "alias" || a.Bag != BagUserMetadata || a.Kind != KindString {
		t.Fatalf("attr = %+v", a)
	}
	if a.WritableBy != PrincipalSelf {
		t.Errorf("writable_by = %q, want self", a.WritableBy)
	}
	if a.ReadableBy != PrincipalSelf {
		t.Errorf("readable_by default = %q, want self (edit implies view)", a.ReadableBy)
	}
	if a.Required || a.Sensitive {
		t.Errorf("required/sensitive defaulted true")
	}
	if a.Rules.MaxLength != DefaultMaxLength {
		t.Errorf("max_length default = %d, want %d", a.Rules.MaxLength, DefaultMaxLength)
	}
	if a.Default != nil {
		t.Errorf("default present when undeclared: %s", a.Default)
	}
}

func TestCompileAdminDefaults(t *testing.T) {
	s := mustCompile(t, `{"attributes":[{"name":"employee_id","bag":"app_metadata","kind":"string"}]}`)
	a := s.Attributes[0]
	if a.WritableBy != PrincipalAdmin {
		t.Errorf("writable_by default = %q, want admin", a.WritableBy)
	}
	if a.ReadableBy != PrincipalAdmin {
		t.Errorf("readable_by default = %q, want admin", a.ReadableBy)
	}
}

func TestCompileExampleT1(t *testing.T) {
	s := mustCompile(t, `{"attributes":[
		{"name":"alias","bag":"user_metadata","display_name":"Alias","description":"public handle","kind":"string","required":false,"sensitive":false,"writable_by":"self","rules":{"max_length":64,"pattern":"^[a-z0-9_-]+$"}},
		{"name":"employee_id","bag":"app_metadata","display_name":"Employee ID","kind":"string","required":true,"sensitive":false,"writable_by":"admin","readable_by":"admin","rules":{"max_length":32}},
		{"name":"date_of_birth","bag":"user_metadata","display_name":"Date of birth","kind":"date","required":false,"sensitive":true,"writable_by":"self","readable_by":"admin","rules":{"min":"1900-01-01"}}
	]}`)
	if len(s.Attributes) != 3 {
		t.Fatalf("attrs = %d, want 3", len(s.Attributes))
	}
	if got := []string{s.Attributes[0].Name, s.Attributes[1].Name, s.Attributes[2].Name}; !equal(got, []string{"alias", "employee_id", "date_of_birth"}) {
		t.Errorf("declaration order lost: %v", got)
	}
	dob := s.Attributes[2]
	if dob.Bag != BagUserMetadata || !dob.Sensitive || dob.WritableBy != PrincipalSelf || dob.ReadableBy != PrincipalAdmin {
		t.Errorf("T1 self-writable sensitive attr in user_metadata not preserved: %+v", dob)
	}
	if dob.Rules.MinDate.IsZero() {
		t.Error("date min rule not parsed")
	}
	if s.Attributes[1].Rules.MaxLength != 32 || s.Attributes[0].Rules.MaxLength != 64 {
		t.Error("declared max_length not honored")
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCompileRejects(t *testing.T) {
	cases := []struct {
		name string
		spec string
		want string // substring of the error
	}{
		{"empty-document", `{}`, "no attributes"},
		{"empty-attributes", `{"attributes":[]}`, "no attributes"},
		{"bad-name-upper", `{"attributes":[{"name":"Alias","bag":"user_metadata","kind":"string"}]}`, "must match"},
		{"bad-name-dash", `{"attributes":[{"name":"-x","bag":"user_metadata","kind":"string"}]}`, "must match"},
		{"bad-name-dot", `{"attributes":[{"name":"a.b","bag":"user_metadata","kind":"string"}]}`, "must match"},
		{"bad-name-dollar", `{"attributes":[{"name":"a$b","bag":"user_metadata","kind":"string"}]}`, "must match"},
		{"long-name", `{"attributes":[{"name":"` + strings.Repeat("a", 65) + `","bag":"user_metadata","kind":"string"}]}`, "must match"},
		{"reserved-name", `{"attributes":[{"name":"name","bag":"user_metadata","kind":"string"}]}`, "reserved"},
		{"reserved-email", `{"attributes":[{"name":"email","bag":"user_metadata","kind":"string"}]}`, "reserved"},
		{"reserved-status", `{"attributes":[{"name":"status","bag":"user_metadata","kind":"string"}]}`, "reserved"},
		{"reserved-keyword", `{"attributes":[{"name":"attributes","bag":"user_metadata","kind":"string"}]}`, "reserved"},
		{"duplicate", `{"attributes":[
			{"name":"alias","bag":"user_metadata","kind":"string"},
			{"name":"alias","bag":"user_metadata","kind":"string"}]}`, "duplicate"},
		{"null-attr", `{"attributes":[null]}`, "null"},
		{"unknown-bag", `{"attributes":[{"name":"a","bag":"bogus","kind":"string"}]}`, "bag"},
		{"unknown-kind", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"datetime"}]}`, "kind"},
		{"unknown-attr-key", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"string","foo":1}]}`, "unknown attribute keys"},
		{"unknown-rule-key", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"string","rules":{"frobnicate":true}}]}`, "unknown rule"},
		{"bad-writable-by", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"string","writable_by":"guest"}]}`, "writable_by"},
		{"bad-readable-by", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"string","readable_by":"guest"}]}`, "readable_by"},
		{"trust-split-self-in-app", `{"attributes":[{"name":"a","bag":"app_metadata","kind":"string","writable_by":"self"}]}`, "trust split"},
		{"enum-without-set", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"enum","writable_by":"self"}]}`, "enum"},
		{"enum-empty-set", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"enum","writable_by":"self","rules":{"enum":[]}}]}`, "enum"},
		{"bad-pattern", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"string","writable_by":"self","rules":{"pattern":"("}}]}`, "pattern"},
		{"max-length-zero", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"string","writable_by":"self","rules":{"max_length":0}}]}`, "max_length"},
		{"max-length-above-ceiling", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"string","writable_by":"self","rules":{"max_length":2049}}]}`, "ceiling"},
		{"min-below-max", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"string","writable_by":"self","rules":{"max_length":10,"min_length":11}}]}`, "min_length"},
		{"max-length-on-number", `{"attributes":[{"name":"a","bag":"app_metadata","kind":"number","writable_by":"admin","rules":{"max_length":100}}]}`, "max_length"},
		{"min-on-string", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"string","writable_by":"self","rules":{"min":5}}]}`, "min"},
		{"max-items-on-string", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"string","writable_by":"self","rules":{"max_items":5}}]}`, "max_items"},
		{"min-gt-max-number", `{"attributes":[{"name":"a","bag":"app_metadata","kind":"number","writable_by":"admin","rules":{"min":9,"max":2}}]}`, "exceeds"},
		{"min-gt-max-date", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"date","writable_by":"self","rules":{"min":"2020-01-01","max":"2019-01-01"}}]}`, "exceeds"},
		{"bad-date-rule", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"date","writable_by":"self","rules":{"min":"not-a-date"}}]}`, "ISO-8601"},
		{"default-violates-pattern", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"string","writable_by":"self","default":"BAD","rules":{"pattern":"^[a-z]+$"}}]}`, "default invalid"},
		{"default-wrong-type", `{"attributes":[{"name":"a","bag":"user_metadata","kind":"string","writable_by":"self","default":42}]}`, "default invalid"},
		{"non-object-doc", `[1,2,3]`, "invalid document"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := compileErr(t, tc.spec); err == nil {
				t.Fatalf("expected compile error containing %q, got nil", tc.want)
			} else if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want contains %q", err, tc.want)
			}
		})
	}
}

func TestCompileEmptyRuleObjectOK(t *testing.T) {
	s := mustCompile(t, `{"attributes":[{"name":"a","bag":"user_metadata","kind":"string","writable_by":"self","rules":{}}]}`)
	if s.Attributes[0].Rules.MaxLength != DefaultMaxLength {
		t.Errorf("empty rules lost the 2048 default")
	}
}
