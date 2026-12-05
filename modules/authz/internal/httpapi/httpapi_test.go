package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/VinodAtwal/Asmita/libs/idempotency"
	"github.com/VinodAtwal/Asmita/modules/authz/internal/catalog"
)

// U3 (`036a` §4): canonical-JSON RequestHash — same method+path+body ⇒
// equal; reordered keys / whitespace-only differences ⇒ equal; a changed
// value or method ⇒ different.
func TestRequestHashCanonical(t *testing.T) {
	base := idempotency.RequestHash(http.MethodPost, "/admin/v1/roles",
		[]byte(`{"name":"engineering-lead","description":"x"}`))
	reordered := idempotency.RequestHash(http.MethodPost, "/admin/v1/roles",
		[]byte(`{ "description": "x", "name": "engineering-lead" }`))
	if base != reordered {
		t.Errorf("reordered/whitespace body: hash = %s, want %s", reordered, base)
	}
	changed := idempotency.RequestHash(http.MethodPost, "/admin/v1/roles",
		[]byte(`{"name":"engineering-lead","description":"y"}`))
	if base == changed {
		t.Error("changed value must change the hash")
	}
	otherMethod := idempotency.RequestHash(http.MethodPatch, "/admin/v1/roles",
		[]byte(`{"name":"engineering-lead","description":"x"}`))
	if base == otherMethod {
		t.Error("different method must change the hash")
	}
	otherPath := idempotency.RequestHash(http.MethodPost, "/admin/v1/permissions",
		[]byte(`{"name":"engineering-lead","description":"x"}`))
	if base == otherPath {
		t.Error("different path must change the hash")
	}
}

// U4 (`036a` §4): DTO golden marshalling — the field sets of §3.6 exactly.
func TestDTOGoldenShapes(t *testing.T) {
	role := catalog.Role{
		ID: "01990000-0000-7000-8000-000000000001", Name: "engineering-lead",
		Description: "d", IsSystem: false, CreatedAt: time.Unix(0, 0).UTC(),
		UpdatedAt: time.Unix(0, 0).UTC(), PermissionCount: 8, UserCount: 6, GroupCount: 2,
	}

	raw, err := json.Marshal(roleToJSON(role))
	if err != nil {
		t.Fatalf("marshal role: %v", err)
	}
	wantRole := `{"id":"01990000-0000-7000-8000-000000000001","name":"engineering-lead",` +
		`"description":"d","is_system":false,"permission_count":8,"user_count":6,` +
		`"group_count":2,"created_at":"1970-01-01T00:00:00Z","updated_at":"1970-01-01T00:00:00Z"}`
	if string(raw) != wantRole {
		t.Errorf("role JSON =\n %s\nwant\n %s", raw, wantRole)
	}

	raw, err = json.Marshal(rolesListResponse{Roles: []roleJSON{roleToJSON(role)}, Total: 42, PolicyVersion: 7})
	if err != nil {
		t.Fatalf("marshal roles list: %v", err)
	}
	wantList := `{"roles":[` + wantRole + `],"total":42,"policy_version":7}`
	if string(raw) != wantList {
		t.Errorf("roles list JSON =\n %s\nwant\n %s", raw, wantList)
	}

	raw, err = json.Marshal(roleDetailResponse{
		Role: roleToJSON(role), PolicyVersion: 7,
		Permissions: []permissionRef{{Name: "user.read", Resource: "user", Description: "List and view users"}},
		Users:       []assignmentJSON{{ID: "u1", Name: "Ada", Missing: false}},
		Groups:      []assignmentJSON{{ID: "g1", Name: "", Missing: true}},
	})
	if err != nil {
		t.Fatalf("marshal detail: %v", err)
	}
	wantDetail := `{"role":` + wantRole + `,"policy_version":7,` +
		`"permissions":[{"name":"user.read","resource":"user","description":"List and view users"}],` +
		`"users":[{"id":"u1","name":"Ada","missing":false}],` +
		`"groups":[{"id":"g1","name":"","missing":true}]}`
	if string(raw) != wantDetail {
		t.Errorf("detail JSON =\n %s\nwant\n %s", raw, wantDetail)
	}

	raw, err = json.Marshal(permissionsListResponse{
		Permissions: []permissionRow{{Name: "user.read", Resource: "user",
			Description: "List and view users", IsSystem: true, BoundTo: 9}},
		Total: 25, PolicyVersion: 7,
	})
	if err != nil {
		t.Fatalf("marshal permissions list: %v", err)
	}
	wantPerms := `{"permissions":[{"name":"user.read","resource":"user","description":` +
		`"List and view users","is_system":true,"bound_to":9}],"total":25,"policy_version":7}`
	if string(raw) != wantPerms {
		t.Errorf("permissions list JSON =\n %s\nwant\n %s", raw, wantPerms)
	}

	// The RFC 9457 problem envelope (writeProblemDoc's exact shape).
	rec := httptest.NewRecorder()
	writeProblem(rec, http.StatusConflict, codeConflict, "role name already exists")
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("problem Content-Type = %q", ct)
	}
	var prob Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &prob); err != nil {
		t.Fatalf("decode problem: %v", err)
	}
	raw, _ = json.Marshal(prob)
	wantProblem := `{"type":"about:blank","title":"Conflict","status":409,` +
		`"detail":"role name already exists","code":"conflict"}`
	if string(raw) != wantProblem {
		t.Errorf("problem JSON = %s, want %s", raw, wantProblem)
	}
}

// U5 (`036a` §4): the error→problem mapping table — one row per sentinel,
// plus ErrKeyReuse's F3 split and the 500 fallback.
func TestMapErrTable(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   string
		field  string
	}{
		{"not found", catalog.ErrNotFound, http.StatusNotFound, codeNotFound, ""},
		{"unknown permission", catalog.ErrUnknownPermission, http.StatusNotFound, codeNotFound, ""},
		{"conflict", catalog.ErrConflict, http.StatusConflict, codeConflict, ""},
		{"system role", &catalog.OpError{Kind: catalog.ErrSystemRole, Detail: "the system role cannot be renamed"},
			http.StatusConflict, codeConflict, ""},
		{"invalid with field", &catalog.OpError{Kind: catalog.ErrInvalid, Field: "permissions",
			Detail: "unknown permission: nope"}, http.StatusUnprocessableEntity, codeUnprocessable, "/permissions"},
		{"invalid bare", catalog.ErrInvalid, http.StatusUnprocessableEntity, codeUnprocessable, ""},
		{"key reuse", idempotency.ErrKeyReuse, http.StatusConflict, codeKeyReuse, ""},
		{"unknown error", errors.New("boom"), http.StatusInternalServerError, codeInternal, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, code, detail, fields := mapErr(c.err)
			if status != c.status || code != c.code {
				t.Fatalf("mapErr(%v) = (%d, %q), want (%d, %q)", c.err, status, code, c.status, c.code)
			}
			if detail == "" {
				t.Error("empty detail")
			}
			if c.field == "" {
				if len(fields) != 0 {
					t.Errorf("fields = %v, want none", fields)
				}
				return
			}
			if len(fields) != 1 || fields[0].Pointer != c.field {
				t.Errorf("fields = %v, want one with pointer %q", fields, c.field)
			}
		})
	}
}

// U5 also pins the 400 row for a missing Idempotency-Key: the wrapper
// rejects it before touching the store, so nil deps prove the ordering.
func TestMissingKeyIs400(t *testing.T) {
	h := newHandler(Config{TenantID: "t1"}, Deps{})
	wrapped := h.idempotent("POST /admin/v1/roles",
		func(_ context.Context, _ *http.Request, _ pgx.Tx, _ []byte) (int, any, error) {
			return http.StatusNoContent, nil, nil
		})

	req := httptest.NewRequest(http.MethodPost, "/admin/v1/roles", nil)
	rec := httptest.NewRecorder()
	wrapped.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	var prob Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &prob); err != nil {
		t.Fatalf("decode problem: %v", err)
	}
	if prob.Code != codeInvalidRequest || prob.Detail != "Idempotency-Key header is required" {
		t.Fatalf("problem = %+v, want invalid_request / Idempotency-Key required", prob)
	}
}

// U8 (`036a` §4): list-query validation — defaults, clamping, and the
// limit/offset/q rejections (400 with the §3.6 messages).
func TestParseListQuery(t *testing.T) {
	cases := []struct {
		name   string
		query  string
		limit  int
		offset int
		err    string
	}{
		{"defaults", "", 50, 0, ""},
		{"limit", "?limit=100", 100, 0, ""},
		{"limit clamped", "?limit=300", 200, 0, ""},
		{"offset", "?offset=10", 50, 10, ""},
		{"q ok", "?q=" + strings.Repeat("a", 256), 50, 0, ""},
		{"limit zero", "?limit=0", 0, 0, "limit must be a positive integer"},
		{"limit garbage", "?limit=abc", 0, 0, "limit must be a positive integer"},
		{"limit negative", "?limit=-5", 0, 0, "limit must be a positive integer"},
		{"offset negative", "?offset=-1", 0, 0, "offset must be a non-negative integer"},
		{"offset garbage", "?offset=x", 0, 0, "offset must be a non-negative integer"},
		{"q too long", "?q=" + strings.Repeat("a", 257), 0, 0, "q must be at most 256 characters"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/admin/v1/roles"+c.query, nil)
			got, ae := parseListQuery(req)
			if c.err != "" {
				if ae == nil {
					t.Fatalf("parseListQuery(%q) err = nil, want %q", c.query, c.err)
				}
				if ae.status != http.StatusBadRequest || ae.prob.Detail != c.err {
					t.Fatalf("parseListQuery(%q) = (%d, %q), want 400 %q",
						c.query, ae.status, ae.prob.Detail, c.err)
				}
				return
			}
			if ae != nil {
				t.Fatalf("parseListQuery(%q) err = %v, want nil", c.query, ae)
			}
			if got.Limit != c.limit || got.Offset != c.offset {
				t.Errorf("parseListQuery(%q) = %+v, want limit=%d offset=%d", c.query, got, c.limit, c.offset)
			}
		})
	}
}

// U8/U5 path-uuid row: a malformed {userID} segment is 400 "invalid userID"
// (body-field uuids are 422 — §3.6 edge table).
func TestPathUUIDBadSegmentIs400(t *testing.T) {
	req := httptest.NewRequest(http.MethodDelete, "/admin/v1/roles/r/users/not-a-uuid", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("userID", "not-a-uuid")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	_, ae := pathUUID(req, "userID")
	if ae == nil {
		t.Fatal("pathUUID(bad) err = nil, want 400")
	}
	if ae.status != http.StatusBadRequest || ae.prob.Detail != "invalid userID" {
		t.Fatalf("pathUUID(bad) = (%d, %q), want 400 invalid userID", ae.status, ae.prob.Detail)
	}

	good := httptest.NewRequest(http.MethodDelete, "/admin/v1/roles/r/users/01990000-0000-7000-8000-000000000001", nil)
	rctx2 := chi.NewRouteContext()
	rctx2.URLParams.Add("userID", "01990000-0000-7000-8000-000000000001")
	good = good.WithContext(context.WithValue(good.Context(), chi.RouteCtxKey, rctx2))
	if u, ae := pathUUID(good, "userID"); ae != nil || u.String() != "01990000-0000-7000-8000-000000000001" {
		t.Fatalf("pathUUID(good) = (%v, %v), want the uuid, nil", u, ae)
	}
}
