package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/VinodAtwal/Asmita/modules/directory/internal/attributeschema"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/identifiers"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/users"
)

func TestRequestHashStable(t *testing.T) {
	a := requestHash("POST", "/admin/v1/users", []byte(`{"email":"a@b.c","name":"A"}`))
	b := requestHash("POST", "/admin/v1/users", []byte(`{ "name": "A", "email": "a@b.c" }`))
	if a != b {
		t.Errorf("hash changed on JSON key order/whitespace: %s vs %s", a, b)
	}
	c := requestHash("POST", "/admin/v1/users", []byte(`{"email":"a@b.c","name":"B"}`))
	if a == c {
		t.Errorf("hash did not change for a different body")
	}
	d := requestHash("PATCH", "/admin/v1/users", []byte(`{"email":"a@b.c","name":"A"}`))
	if a == d {
		t.Errorf("request hash must include the method")
	}
}

func TestRouteTable(t *testing.T) {
	routes := AdminRoutes(Config{}, Deps{})
	if len(routes) != 19 {
		t.Fatalf("route count = %d, want 19", len(routes))
	}
	// Every mutation (POST/PATCH/DELETE) must be present with its exact surface.
	want := map[string]bool{
		"POST /admin/v1/users":                          true,
		"PATCH /admin/v1/users/{id}":                    true,
		"DELETE /admin/v1/users/{id}":                   true,
		"POST /admin/v1/groups":                         true,
		"PATCH /admin/v1/groups/{id}":                   true,
		"DELETE /admin/v1/groups/{id}":                  true,
		"POST /admin/v1/groups/{id}/members":            true,
		"DELETE /admin/v1/groups/{id}/members/{userID}": true,
		"POST /admin/v1/attribute-schema":               true,
		"PUT /admin/v1/tenant-config":                   true,
	}
	got := map[string]bool{}
	for _, r := range routes {
		got[r.Method+" "+r.Path] = true
		if r.Handler == nil {
			t.Errorf("route %s %s has nil handler", r.Method, r.Path)
		}
	}
	for s := range want {
		if !got[s] {
			t.Errorf("missing mutation route surface %q", s)
		}
	}
}

func TestProblemMarshalling(t *testing.T) {
	rec := httptest.NewRecorder()
	writeProblem(rec, http.StatusUnprocessableEntity, codeUnprocessable, "validation failed",
		FieldError{Pointer: "/email", Detail: "must be a valid email address"})
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("Content-Type=%q, want application/problem+json", ct)
	}
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("status=%d, want 422", rec.Code)
	}
	var p Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("unmarshal problem: %v", err)
	}
	if p.Code != codeUnprocessable || p.Status != http.StatusUnprocessableEntity {
		t.Errorf("problem=%+v", p)
	}
	if len(p.Errors) != 1 || p.Errors[0].Pointer != "/email" {
		t.Errorf("field errors=%+v", p.Errors)
	}
}

func TestFieldErrorsMapping(t *testing.T) {
	errs := []error{
		&attributeschema.Error{Bag: "user_metadata", Attr: "email", Message: "must be a string"},
		&attributeschema.Error{Bag: "user_metadata", Attr: "", Message: "unknown attribute"},
	}
	fields := users.FieldErrors(errs)
	if len(fields) != 2 {
		t.Fatalf("fields=%d, want 2", len(fields))
	}
	if fields[0].Pointer != "/email" {
		t.Errorf("pointer=%q, want /email", fields[0].Pointer)
	}
	if fields[1].Pointer != "" {
		t.Errorf("bag-wide pointer=%q, want empty", fields[1].Pointer)
	}
}

func TestMapIdentifierErrUsernameAtSign(t *testing.T) {
	err := mapIdentifierErr(identifiers.ErrUsernameAtSign)
	p, ok := err.(*apiError)
	if !ok {
		t.Fatalf("mapIdentifierErr(ErrUsernameAtSign) = %T, want *apiError", err)
	}
	if p.status != http.StatusUnprocessableEntity || p.code != codeUnprocessable {
		t.Errorf("status/code = %d/%s, want 422/%s", p.status, p.code, codeUnprocessable)
	}
	if want := "username may not contain @ — @ is reserved for email addresses"; p.detail != want {
		t.Errorf("detail=%q, want %q", p.detail, want)
	}
}
