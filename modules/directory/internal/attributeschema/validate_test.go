package attributeschema

import (
	"encoding/json"
	"strings"
	"testing"
)

// schemaSample covers every kind across the two bags (010 §3.2 vocabulary).
const schemaSample = `{"attributes":[
	{"name":"alias","bag":"user_metadata","kind":"string","required":false,"sensitive":false,"writable_by":"self","rules":{"max_length":64,"pattern":"^[a-z0-9_-]+$"}},
	{"name":"employee_id","bag":"app_metadata","kind":"string","required":true,"sensitive":false,"writable_by":"admin","rules":{"max_length":32}},
	{"name":"date_of_birth","bag":"user_metadata","kind":"date","required":false,"sensitive":true,"writable_by":"self","readable_by":"admin","rules":{"min":"1900-01-01"}},
	{"name":"level","bag":"app_metadata","kind":"number","required":false,"sensitive":false,"writable_by":"admin","rules":{"min":1,"max":10}},
	{"name":"is_verified","bag":"user_metadata","kind":"boolean","required":false,"sensitive":false,"writable_by":"self"},
	{"name":"homepage","bag":"user_metadata","kind":"uri","required":false,"sensitive":false,"writable_by":"self"},
	{"name":"contact","bag":"user_metadata","kind":"email","required":false,"sensitive":false,"writable_by":"self"},
	{"name":"mobile","bag":"user_metadata","kind":"phone","required":false,"sensitive":false,"writable_by":"self"},
	{"name":"role","bag":"app_metadata","kind":"enum","required":false,"sensitive":false,"writable_by":"admin","rules":{"enum":["owner","member","viewer"]}},
	{"name":"tags","bag":"user_metadata","kind":"array","required":false,"sensitive":false,"writable_by":"self","rules":{"max_items":3,"unique_items":true}},
	{"name":"title","bag":"app_metadata","kind":"string","required":false,"sensitive":false,"writable_by":"admin","default":"Engineer"}
]}`

func raw(v string) json.RawMessage { return json.RawMessage(v) }

func vm(s *Schema, bag string, existing, input map[string]json.RawMessage) (map[string]json.RawMessage, []error) {
	return s.ValidateBag(bag, existing, input)
}

func hasErr(errs []error, rule string) bool {
	for _, e := range errs {
		if ee, ok := e.(*Error); ok && ee.Rule == rule {
			return true
		}
	}
	return false
}

func TestValidateUnknownNameRejected(t *testing.T) {
	s := mustCompile(t, schemaSample)
	_, errs := vm(s, "user_metadata", nil, map[string]json.RawMessage{"not_declared": raw(`"x"`)})
	if !hasErr(errs, "unknown") {
		t.Fatalf("unknown-name must be rejected (default-deny), got %v", errs)
	}
}

func TestValidateRequiredOnMerge(t *testing.T) {
	s := mustCompile(t, schemaSample)
	// Create: nothing present, required employee_id missing => error.
	if _, errs := vm(s, "app_metadata", nil, nil); !hasErr(errs, "required") {
		t.Fatalf("create missing required employee_id must fail, got %v", errs)
	}
	// Patch: existing carries the required field, input omits it => OK (F8).
	existing := map[string]json.RawMessage{"employee_id": raw(`"E-1"`)}
	if _, errs := vm(s, "app_metadata", existing, nil); len(errs) != 0 {
		t.Fatalf("patch omitting untouched required field must pass, got %v", errs)
	}
	// Null on required = absent => error.
	if _, errs := vm(s, "app_metadata", nil, map[string]json.RawMessage{"employee_id": raw(`null`)}); !hasErr(errs, "required") {
		t.Fatal("null on required attribute must fail")
	}
}

func TestValidateDefaultApplied(t *testing.T) {
	// Defaults apply when a REQUIRED attribute is missing (010 §3.2 "default"):
	// title is filled from its default; employee_id stays a required error.
	s := mustCompile(t, `{"attributes":[
		{"name":"employee_id","bag":"app_metadata","kind":"string","required":true,"writable_by":"admin","rules":{"max_length":32}},
		{"name":"title","bag":"app_metadata","kind":"string","required":true,"writable_by":"admin","default":"Engineer"}
	]}`)
	merged, errs := vm(s, "app_metadata", nil, nil)
	if len(errs) != 1 || !hasErr(errs, "required") {
		t.Fatalf("errs = %v, want exactly the employee_id required error", errs)
	}
	if string(merged["title"]) != `"Engineer"` {
		t.Errorf("default not applied to merged: title = %s", merged["title"])
	}
}

func TestValidateNullMeansAbsent(t *testing.T) {
	s := mustCompile(t, schemaSample)
	existing := map[string]json.RawMessage{"alias": raw(`"bob"`)}
	merged, errs := vm(s, "user_metadata", existing, map[string]json.RawMessage{"alias": raw(`null`)})
	if len(errs) != 0 {
		t.Fatalf("optional null must be valid, got %v", errs)
	}
	if _, ok := merged["alias"]; ok {
		t.Error("alias must be removed (null = absent)")
	}
}

func TestValidateKinds(t *testing.T) {
	s := mustCompile(t, schemaSample)
	cases := []struct {
		name  string
		bag   string
		attr  string
		value string
		ok    bool
	}{
		{name: "number-ok", bag: "app_metadata", attr: "level", value: `5`, ok: true},
		{name: "number-min", bag: "app_metadata", attr: "level", value: `0`, ok: false},
		{name: "number-max", bag: "app_metadata", attr: "level", value: `11`, ok: false},
		{name: "number-not-number", bag: "app_metadata", attr: "level", value: `"5"`, ok: false},
		{name: "bool-ok", bag: "user_metadata", attr: "is_verified", value: `true`, ok: true},
		{name: "bool-not-bool", bag: "user_metadata", attr: "is_verified", value: `"true"`, ok: false},
		{name: "date-ok", bag: "user_metadata", attr: "date_of_birth", value: `"2000-06-15"`, ok: true},
		{name: "date-before-min", bag: "user_metadata", attr: "date_of_birth", value: `"1899-06-15"`, ok: false},
		{name: "date-format", bag: "user_metadata", attr: "date_of_birth", value: `"2000-6-15"`, ok: false},
		{name: "date-not-string", bag: "user_metadata", attr: "date_of_birth", value: `20000615`, ok: false},
		{name: "uri-ok", bag: "user_metadata", attr: "homepage", value: `"https://ex.com/a"`, ok: true},
		{name: "uri-broken", bag: "user_metadata", attr: "homepage", value: `"not a uri"`, ok: false},
		{name: "email-ok", bag: "user_metadata", attr: "contact", value: `"a@b.com"`, ok: true},
		{name: "email-wrong", bag: "user_metadata", attr: "contact", value: `"a@"`, ok: false},
		{name: "phone-ok", bag: "user_metadata", attr: "mobile", value: `"+919876543210"`, ok: true},
		{name: "phone-missing-plus", bag: "user_metadata", attr: "mobile", value: `"919876543210"`, ok: false},
		{name: "enum-ok", bag: "app_metadata", attr: "role", value: `"owner"`, ok: true},
		{name: "enum-out", bag: "app_metadata", attr: "role", value: `"superuser"`, ok: false},
		{name: "array-ok", bag: "user_metadata", attr: "tags", value: `["a","b"]`, ok: true},
		{name: "array-too-many", bag: "user_metadata", attr: "tags", value: `["a","b","c","d"]`, ok: false},
		{name: "array-dup", bag: "user_metadata", attr: "tags", value: `["a","a"]`, ok: false},
		{name: "array-not-strings", bag: "user_metadata", attr: "tags", value: `[1,2]`, ok: false},
		{name: "string-pattern-ok", bag: "user_metadata", attr: "alias", value: `"bob_1"`, ok: true},
		{name: "string-pattern-bad", bag: "user_metadata", attr: "alias", value: `"Bob!"`, ok: false},
		{name: "string-max-length", bag: "user_metadata", attr: "alias", value: `"` + strings.Repeat("a", 65) + `"`, ok: false},
		{name: "employee-ok", bag: "app_metadata", attr: "employee_id", value: `"E-1"`, ok: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := map[string]json.RawMessage{tc.attr: raw(tc.value)}
			if tc.bag == "app_metadata" && tc.attr != "employee_id" {
				input["employee_id"] = raw(`"E-1"`)
			}
			_, errs := vm(s, tc.bag, nil, input)
			got := len(errs) == 0
			if got != tc.ok {
				t.Fatalf("value %s => errs %v, want ok=%v", tc.value, errs, tc.ok)
			}
		})
	}
}

func TestValidateDefaultMaxLength(t *testing.T) {
	s := mustCompile(t, `{"attributes":[
		{"name":"bio","bag":"user_metadata","kind":"string","writable_by":"self"}
	]}`)
	ok := strings.Repeat("a", DefaultMaxLength)
	if _, errs := vm(s, "user_metadata", nil, map[string]json.RawMessage{"bio": raw(`"` + ok + `"`)}); len(errs) != 0 {
		t.Fatalf("2048 chars must pass the default cap, got %v", errs)
	}
	over := strings.Repeat("a", DefaultMaxLength+1)
	if _, errs := vm(s, "user_metadata", nil, map[string]json.RawMessage{"bio": raw(`"` + over + `"`)}); !hasErr(errs, "max_length") {
		t.Fatalf("2049 chars must fail the default cap, got %v", errs)
	}
}

func TestValidateBagSizeCap(t *testing.T) {
	s := mustCompile(t, `{"attributes":[
		{"name":"tags","bag":"user_metadata","kind":"array","writable_by":"self","rules":{"max_items":20,"unique_items":true}}
	]}`)
	var elems []string
	for i := 0; i < 20; i++ {
		elems = append(elems, strings.Repeat("x", 2000))
	}
	b, _ := json.Marshal(elems)
	_, errs := vm(s, "user_metadata", nil, map[string]json.RawMessage{"tags": raw(string(b))})
	if !hasErr(errs, "size") {
		t.Fatalf("bag over 32 KiB must fail with a size error, got %v", errs)
	}
}

func TestValidateFullFailureSemantics(t *testing.T) {
	s := mustCompile(t, schemaSample)
	_, errs := vm(s, "app_metadata", nil, map[string]json.RawMessage{
		"employee_id":  raw(`"E"`), // valid
		"undeclared":   raw(`"x"`), // unknown
		"employee_idx": raw(`"y"`), // unknown
	})
	if !hasErr(errs, "unknown") {
		t.Fatalf("expected unknown errors, got %v", errs)
	}
}

func TestValidateErrorsNeverContainValues(t *testing.T) {
	s := mustCompile(t, schemaSample)
	secret := "SuPer-SeCrEt-DoB-1975"
	_, errs := vm(s, "user_metadata", nil, map[string]json.RawMessage{
		"date_of_birth": raw(`"1975-13-99"`), // invalid date value
	})
	for _, e := range errs {
		if strings.Contains(e.Error(), secret) {
			t.Fatalf("error leaks an attribute value: %v", e)
		}
		if strings.Contains(e.Error(), "1975") {
			t.Fatalf("error leaks value material (date): %v", e)
		}
	}
}

func TestJsonDepth(t *testing.T) {
	cases := []struct {
		raw  string
		want int
	}{
		{`"x"`, 1},
		{`7`, 1},
		{`true`, 1},
		{`null`, 1},
		{`{}`, 1},
		{`{"a":1}`, 2},
		{`{"a":{"b":1}}`, 3},
		{`[1,2]`, 2},
		{`[[["x"]]]`, 4},
		{`[[[["x"]]]]`, 5},
	}
	for _, tc := range cases {
		if got := jsonDepth(raw(tc.raw)); got != tc.want {
			t.Errorf("jsonDepth(%s) = %d, want %d", tc.raw, got, tc.want)
		}
	}
}

func TestValidateBagName(t *testing.T) {
	s := mustCompile(t, schemaSample)
	if _, errs := vm(s, "bogus", nil, nil); !hasErr(errs, "bag") {
		t.Fatalf("unknown bag must error, got %v", errs)
	}
}
