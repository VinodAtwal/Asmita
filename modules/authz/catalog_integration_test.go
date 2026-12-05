//go:build integration

package authz

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditpkg "github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authz/internal/catalog"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// Module-root integration proofs I2–I13 (`036a` §4) against real Postgres:
// the real AdminRoutes + store + idempotency + audit recorder, mounted on a
// chi router exactly like gateway.go:34. The PrincipalReader is a local
// fake (the boundary test forbids importing modules/directory root from a
// module test; the real seam is proven directory-side by I16 and live by the
// Done-when walk). Tenant ids are fabricated strings — authz has no FK to
// directory.tenants (C12) — so no directory table is ever touched here.

const testRegion = "r1"

// fakePrincipals is the consumer-side stand-in for contract.PrincipalReader:
// it models "the tenant's ACTIVE principals" — deactivation removes the key,
// which the contract defines as indistinguishable from unknown.
type fakePrincipals struct {
	mu     sync.Mutex
	users  map[string]map[string]contract.PrincipalRef
	groups map[string]map[string]contract.PrincipalRef
}

func newFakePrincipals() *fakePrincipals {
	return &fakePrincipals{
		users:  map[string]map[string]contract.PrincipalRef{},
		groups: map[string]map[string]contract.PrincipalRef{},
	}
}

func (f *fakePrincipals) Users(_ context.Context, tenantID string, ids []string) (map[string]contract.PrincipalRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]contract.PrincipalRef{}
	for _, id := range ids {
		if ref, ok := f.users[tenantID][id]; ok {
			out[id] = ref
		}
	}
	return out, nil
}

func (f *fakePrincipals) Groups(_ context.Context, tenantID string, ids []string) (map[string]contract.PrincipalRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]contract.PrincipalRef{}
	for _, id := range ids {
		if ref, ok := f.groups[tenantID][id]; ok {
			out[id] = ref
		}
	}
	return out, nil
}

func (f *fakePrincipals) addUser(tenantID, id, name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.users[tenantID] == nil {
		f.users[tenantID] = map[string]contract.PrincipalRef{}
	}
	f.users[tenantID][id] = contract.PrincipalRef{ID: id, Name: name}
}

func (f *fakePrincipals) addGroup(tenantID, id, name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.groups[tenantID] == nil {
		f.groups[tenantID] = map[string]contract.PrincipalRef{}
	}
	f.groups[tenantID][id] = contract.PrincipalRef{ID: id, Name: name}
}

// deactivate removes the principal — from the API's view it is now missing.
func (f *fakePrincipals) deactivate(tenantID, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.users[tenantID], id)
	delete(f.groups[tenantID], id)
}

var _ contract.PrincipalReader = (*fakePrincipals)(nil)

// ---------- response shapes (parse helpers) ----------

type roleBody struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	IsSystem        bool   `json:"is_system"`
	PermissionCount int64  `json:"permission_count"`
	UserCount       int64  `json:"user_count"`
	GroupCount      int64  `json:"group_count"`
}

type rolesList struct {
	Roles         []roleBody `json:"roles"`
	Total         int64      `json:"total"`
	PolicyVersion int64      `json:"policy_version"`
}

type roleEnvelope struct {
	Role roleBody `json:"role"`
}

type principalBody struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Missing bool   `json:"missing"`
}

type detailEnvelope struct {
	Role          roleBody        `json:"role"`
	PolicyVersion int64           `json:"policy_version"`
	Permissions   []principalBody `json:"permissions"`
	Users         []principalBody `json:"users"`
	Groups        []principalBody `json:"groups"`
}

type problemBody struct {
	Status int    `json:"status"`
	Code   string `json:"code"`
	Detail string `json:"detail"`
	Errors []struct {
		Pointer string `json:"pointer"`
		Detail  string `json:"detail"`
	} `json:"errors"`
}

// ---------- fixture ----------

type fixture struct {
	sys    *pgxpool.Pool // system_batch: seed + authz cleanup (BYPASSRLS)
	owner  *pgxpool.Pool // superuser DSN: the audit read/cleanup path
	tenant *pgxpool.Pool // tenant_app: the request path (RLS enforced)
	audit  *auditpkg.Store
	seam   *fakePrincipals
	log    *slog.Logger
	t1     string // seeded tenant
	t2     string // empty tenant
	active string // t1's active user id (known to the seam)
	group  string // t1's active group id (known to the seam)
	seq    atomic.Int64
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	dsn := envOr("DATABASE_URL", "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable")
	ctx := context.Background()

	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	t.Cleanup(owner.Close)
	sys, err := tenancy.NewSystemPool(ctx, envOr("SYSTEM_DATABASE_URL", dsn))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(sys.Close)
	tenant, err := tenancy.NewTenantPool(ctx, envOr("TENANT_DATABASE_URL", dsn))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(tenant.Close)

	f := &fixture{
		sys:    sys,
		owner:  owner,
		tenant: tenant,
		audit:  auditpkg.NewStore(owner),
		seam:   newFakePrincipals(),
		log:    slog.New(slog.NewTextHandler(os.Stderr, nil)),
		t1:     uuid.NewString(),
		t2:     uuid.NewString(),
		active: uuid.NewString(),
		group:  uuid.NewString(),
	}
	f.cleanupTenants(t, f.t1, f.t2)
	t.Cleanup(func() { f.cleanupTenants(t, f.t1, f.t2) })

	if err := SeedBuiltin(ctx, sys, tenancy.Tenant{ID: f.t1, Region: testRegion}); err != nil {
		t.Fatalf("seed t1: %v", err)
	}
	f.seam.addUser(f.t1, f.active, "Ada Lovelace")
	f.seam.addGroup(f.t1, f.group, "Platform")
	return f
}

// cleanupTenants removes every authz row + audit row of the given tenants
// (test isolation; runs on the BYPASSRLS pools, never the request path).
func (f *fixture) cleanupTenants(t *testing.T, ids ...string) {
	t.Helper()
	ctx := context.Background()
	for _, id := range ids {
		for _, table := range []string{
			"idempotency_keys", "policy_state", "role_group_assignments",
			"role_user_assignments", "role_permissions", "roles", "permissions",
		} {
			if _, err := f.sys.Exec(ctx, `DELETE FROM authz.`+table+` WHERE tenant_id = $1`, id); err != nil {
				t.Errorf("cleanup %s: %v", table, err)
			}
		}
		// audit_log is append-only (D006 trigger blocks DELETE); isolation is
		// natural — tenant ids are fresh uuids per run, so rows never collide.
	}
}

// do builds the real route table for tenantID (gateway.go:34 mount) and
// serves one request through it. key == "" sends no Idempotency-Key header.
func (f *fixture) do(t *testing.T, tenantID, method, path, key, body string) (int, []byte, http.Header) {
	t.Helper()
	r := chi.NewRouter()
	for _, rt := range AdminRoutes(
		AdminConfig{TenantID: tenantID, Region: testRegion},
		AdminDeps{TenantPool: f.tenant, Audit: f.audit, Log: f.log, Principals: f.seam},
	) {
		r.Method(rt.Method, rt.Path, rt.Handler)
	}
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes(), rec.Header()
}

func (f *fixture) key() string {
	return "k-" + uuid.NewString()
}

func decodeBody[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	return v
}

func mustCode(t *testing.T, got, want int, out []byte) {
	t.Helper()
	if got != want {
		t.Fatalf("status = %d, want %d (body: %s)", got, want, out)
	}
}

func (f *fixture) policyVersion(t *testing.T, tenantID string) int64 {
	t.Helper()
	var v int64
	if err := f.sys.QueryRow(context.Background(),
		`SELECT version FROM authz.policy_state WHERE tenant_id = $1`, tenantID).Scan(&v); err != nil {
		t.Fatalf("policy version: %v", err)
	}
	return v
}

func (f *fixture) count(t *testing.T, table, tenantID string) int64 {
	t.Helper()
	var n int64
	if err := f.sys.QueryRow(context.Background(),
		`SELECT count(*) FROM authz.`+table+` WHERE tenant_id = $1`, tenantID).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

type auditRow struct {
	Subject string
	Actor   string
	Payload map[string]any
}

func (f *fixture) auditRows(t *testing.T, tenantID, action string) []auditRow {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `
		SELECT subject, actor, payload
		FROM audit.audit_log
		WHERE tenant_id = $1 AND action = $2
		ORDER BY occurred_at`, tenantID, action)
	if err != nil {
		t.Fatalf("audit rows: %v", err)
	}
	defer rows.Close()
	out := []auditRow{}
	for rows.Next() {
		var r auditRow
		var payload []byte
		if err := rows.Scan(&r.Subject, &r.Actor, &payload); err != nil {
			t.Fatalf("scan audit row: %v", err)
		}
		if err := json.Unmarshal(payload, &r.Payload); err != nil {
			t.Fatalf("decode audit payload %q: %v", payload, err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("audit rows: %v", err)
	}
	return out
}

// payloadKeys returns the payload's key set for exact-shape assertions.
func payloadKeys(p map[string]any) map[string]bool {
	out := map[string]bool{}
	for k := range p {
		out[k] = true
	}
	return out
}

func assertKeys(t *testing.T, what string, got map[string]bool, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s payload keys = %v, want %v", what, got, want)
	}
	for _, k := range want {
		if !got[k] {
			t.Fatalf("%s payload keys = %v, want %v (missing %q)", what, got, want, k)
		}
	}
}

// ---------- I2 tenant scoping ----------

func TestI2TenantScoping(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	code, out, _ := f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", f.key(),
		`{"name":"t1-role","description":""}`)
	mustCode(t, code, http.StatusCreated, out)

	// t2 sees an empty world.
	code, out, _ = f.do(t, f.t2, http.MethodGet, "/admin/v1/roles", "", "")
	mustCode(t, code, http.StatusOK, out)
	if list := decodeBody[rolesList](t, out); list.Total != 0 || len(list.Roles) != 0 {
		t.Fatalf("t2 list = %+v, want empty", list)
	}

	// t2 addressing t1's role name ⇒ 404 on all three verbs.
	code, out, _ = f.do(t, f.t2, http.MethodGet, "/admin/v1/roles/t1-role", "", "")
	mustCode(t, code, http.StatusNotFound, out)
	code, out, _ = f.do(t, f.t2, http.MethodPatch, "/admin/v1/roles/t1-role", f.key(),
		`{"description":"x"}`)
	mustCode(t, code, http.StatusNotFound, out)
	code, out, _ = f.do(t, f.t2, http.MethodDelete, "/admin/v1/roles/t1-role", f.key(), "")
	mustCode(t, code, http.StatusNotFound, out)

	// A direct cross-tenant INSERT under t2's GUC ⇒ WITH CHECK rejects.
	tx, err := f.tenant.Begin(ctx)
	if err != nil {
		t.Fatalf("begin probe tx: %v", err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, f.t2); err != nil {
		t.Fatalf("set GUC: %v", err)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO authz.roles (id, tenant_id, region, name) VALUES ($1, $2, $3, 'probe')`,
		uuid.NewString(), f.t1, testRegion)
	if err == nil {
		t.Fatal("cross-tenant INSERT under t2's GUC succeeded, want WITH CHECK rejection")
	}
	_ = tx.Rollback(ctx)

	// With NO GUC under tenant_app, RLS FORCE yields 0 rows (M1.6 posture).
	tx2, err := f.tenant.Begin(ctx)
	if err != nil {
		t.Fatalf("begin no-GUC tx: %v", err)
	}
	defer func() { _ = tx2.Rollback(ctx) }()
	var n int64
	if err := tx2.QueryRow(ctx, `SELECT count(*) FROM authz.roles`).Scan(&n); err != nil {
		t.Fatalf("no-GUC count: %v", err)
	}
	if n != 0 {
		t.Fatalf("no-GUC count = %d, want 0 (RLS FORCE)", n)
	}
}

// ---------- I3 seed idempotency ----------

func TestI3SeedIdempotent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	t3 := uuid.NewString()
	f.cleanupTenants(t, t3)
	t.Cleanup(func() { f.cleanupTenants(t, t3) })
	tenant := tenancy.Tenant{ID: t3, Region: testRegion}

	assertSeed := func(stage string) {
		t.Helper()
		if perms, sys := f.count(t, "permissions", t3), countWhere(t, f, "permissions", t3, "is_system"); perms != 25 || sys != 25 {
			t.Fatalf("%s: permissions = %d (system %d), want 25/25", stage, perms, sys)
		}
		if bindings := f.count(t, "role_permissions", t3); bindings != 25 {
			t.Fatalf("%s: bindings = %d, want 25", stage, bindings)
		}
		var isAdmin bool
		if err := f.sys.QueryRow(ctx,
			`SELECT is_system FROM authz.roles WHERE tenant_id = $1 AND lower(name) = 'tenant-admin'`,
			t3).Scan(&isAdmin); err != nil {
			t.Fatalf("%s: tenant-admin: %v", stage, err)
		}
		if !isAdmin {
			t.Fatalf("%s: tenant-admin is_system = false", stage)
		}
		if v := f.policyVersion(t, t3); v != 1 {
			t.Fatalf("%s: policy_version = %d, want 1 (seed never bumps)", stage, v)
		}
	}

	if err := SeedBuiltin(ctx, f.sys, tenant); err != nil {
		t.Fatalf("seed #1: %v", err)
	}
	assertSeed("first run")
	if err := SeedBuiltin(ctx, f.sys, tenant); err != nil {
		t.Fatalf("seed #2: %v", err)
	}
	assertSeed("second run")
}

func countWhere(t *testing.T, f *fixture, table, tenantID, predicate string) int64 {
	t.Helper()
	var n int64
	if err := f.sys.QueryRow(context.Background(),
		`SELECT count(*) FROM authz.`+table+` WHERE tenant_id = $1 AND `+predicate, tenantID).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// ---------- I4 role CRUD + idempotency ----------

func TestI4CRUDAndIdempotency(t *testing.T) {
	f := newFixture(t)
	v0 := f.policyVersion(t, f.t1)

	key := f.key()
	body := `{"name":"engineering-lead","description":"d","permissions":["user.read","user.write"]}`
	code, out, hdr := f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", key, body)
	mustCode(t, code, http.StatusCreated, out)
	if loc := hdr.Get("Location"); loc != "" {
		t.Errorf("Location header = %q, want none (F8)", loc)
	}
	created := decodeBody[roleEnvelope](t, out)
	if created.Role.PermissionCount != 2 {
		t.Errorf("permission_count = %d, want 2", created.Role.PermissionCount)
	}

	// Exactly one audit row with the exact §3.7 payload keys (metadata-only).
	rows := f.auditRows(t, f.t1, catalog.ActionRoleCreate)
	if len(rows) != 1 {
		t.Fatalf("role.create audit rows = %d, want 1", len(rows))
	}
	r0 := rows[0]
	assertKeys(t, "role.create", payloadKeys(r0.Payload),
		"resource_type", "resource_id", "name", "description", "permissions")
	if r0.Subject != "role/"+created.Role.ID || r0.Actor != "admin" {
		t.Errorf("audit row = %+v, want subject role/%s, actor admin", r0, created.Role.ID)
	}
	if v := f.policyVersion(t, f.t1); v != v0+1 {
		t.Errorf("policy_version = %d, want %d", v, v0+1)
	}

	// Replay, same key + same values (different whitespace/key order —
	// canonical hash) ⇒ byte-identical status+body, no second audit, no bump.
	body2 := `{ "permissions": ["user.read", "user.write"], "description": "d", "name": "engineering-lead" }`
	code2, out2, _ := f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", key, body2)
	mustCode(t, code2, http.StatusCreated, out2)
	if !bytes.Equal(out, out2) {
		t.Errorf("replay body = %s, want byte-identical %s", out2, out)
	}
	if n := len(f.auditRows(t, f.t1, catalog.ActionRoleCreate)); n != 1 {
		t.Errorf("role.create audit rows after replay = %d, want 1", n)
	}
	if v := f.policyVersion(t, f.t1); v != v0+1 {
		t.Errorf("policy_version after replay = %d, want %d", v, v0+1)
	}

	// Same key, different values ⇒ 409 idempotency_key_reuse (F3 split).
	code3, out3, _ := f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", key, `{"name":"other-role"}`)
	mustCode(t, code3, http.StatusConflict, out3)
	if p := decodeBody[problemBody](t, out3); p.Code != "idempotency_key_reuse" {
		t.Errorf("problem code = %q, want idempotency_key_reuse", p.Code)
	}

	// Missing key ⇒ 400.
	code4, out4, _ := f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", "", body)
	mustCode(t, code4, http.StatusBadRequest, out4)

	// PATCH ⇒ 200 + one update audit + one bump.
	code5, out5, _ := f.do(t, f.t1, http.MethodPatch, "/admin/v1/roles/engineering-lead", f.key(),
		`{"description":"d2"}`)
	mustCode(t, code5, http.StatusOK, out5)
	if n := len(f.auditRows(t, f.t1, catalog.ActionRoleUpdate)); n != 1 {
		t.Errorf("role.update audit rows = %d, want 1", n)
	}
	if v := f.policyVersion(t, f.t1); v != v0+2 {
		t.Errorf("policy_version after PATCH = %d, want %d", v, v0+2)
	}

	// DELETE ⇒ 204 (empty body) + audit with the PRE-DELETE counts.
	code6, out6, _ := f.do(t, f.t1, http.MethodDelete, "/admin/v1/roles/engineering-lead", f.key(), "")
	mustCode(t, code6, http.StatusNoContent, out6)
	if len(out6) != 0 {
		t.Errorf("204 body = %q, want empty", out6)
	}
	delRows := f.auditRows(t, f.t1, catalog.ActionRoleDelete)
	if len(delRows) != 1 {
		t.Fatalf("role.delete audit rows = %d, want 1", len(delRows))
	}
	assertKeys(t, "role.delete", payloadKeys(delRows[0].Payload),
		"resource_type", "resource_id", "name", "permission_count", "user_count", "group_count")
	if got := delRows[0].Payload["permission_count"]; got != float64(2) {
		t.Errorf("pre-delete permission_count = %v, want 2", got)
	}
}

// ---------- I5 no-op PATCH ----------

func TestI5NoOpPatch(t *testing.T) {
	f := newFixture(t)
	code, out, _ := f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", f.key(),
		`{"name":"noop-role","description":"same"}`)
	mustCode(t, code, http.StatusCreated, out)

	v := f.policyVersion(t, f.t1)
	for name, patch := range map[string]string{
		"identical description": `{"description":"same"}`,
		"identical name":        `{"name":"noop-role"}`,
		"empty object":          `{}`,
	} {
		code, out, _ := f.do(t, f.t1, http.MethodPatch, "/admin/v1/roles/noop-role", f.key(), patch)
		mustCode(t, code, http.StatusOK, out)
		if got := f.policyVersion(t, f.t1); got != v {
			t.Fatalf("%s: policy_version = %d, want %d (no bump)", name, got, v)
		}
		if n := len(f.auditRows(t, f.t1, catalog.ActionRoleUpdate)); n != 0 {
			t.Fatalf("%s: role.update audit rows = %d, want 0", name, n)
		}
	}
}

// ---------- I6 bump monotonic ----------

func TestI6BumpMonotonic(t *testing.T) {
	f := newFixture(t)
	v0 := f.policyVersion(t, f.t1)

	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			code, _, _ := f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", f.key(),
				fmt.Sprintf(`{"name":"conc-%d"}`, i))
			codes[i] = code
		}(i)
	}
	wg.Wait()
	for i, c := range codes {
		if c != http.StatusCreated {
			t.Errorf("concurrent create %d status = %d, want 201", i, c)
		}
	}
	// Two bumps from v0: v0+2 proves no lost update (a lost bump lands v0+1).
	if v := f.policyVersion(t, f.t1); v != v0+2 {
		t.Errorf("policy_version = %d, want %d (two distinct consecutive bumps)", v, v0+2)
	}
}

// ---------- I7 system-role matrix (Q-S1(b)) ----------

func TestI7SystemRoleMatrix(t *testing.T) {
	f := newFixture(t)

	code, out, _ := f.do(t, f.t1, http.MethodDelete, "/admin/v1/roles/tenant-admin", f.key(), "")
	mustCode(t, code, http.StatusConflict, out)

	code, out, _ = f.do(t, f.t1, http.MethodPatch, "/admin/v1/roles/tenant-admin", f.key(),
		`{"name":"admin"}`)
	mustCode(t, code, http.StatusConflict, out)

	code, out, _ = f.do(t, f.t1, http.MethodPatch, "/admin/v1/roles/tenant-admin", f.key(),
		`{"description":"updated"}`)
	mustCode(t, code, http.StatusOK, out)

	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/tenant-admin/permissions", f.key(),
		`{"name":"user.read"}`)
	mustCode(t, code, http.StatusConflict, out)

	code, out, _ = f.do(t, f.t1, http.MethodDelete, "/admin/v1/roles/tenant-admin/permissions/user.read", f.key(), "")
	mustCode(t, code, http.StatusConflict, out)

	// Assignments on the system role stay allowed (204) — the seam knows f.active.
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/tenant-admin/users", f.key(),
		fmt.Sprintf(`{"user_id":%q}`, f.active))
	mustCode(t, code, http.StatusNoContent, out)
}

// ---------- I8 name rules ----------

func TestI8NameRules(t *testing.T) {
	f := newFixture(t)

	code, out, _ := f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", f.key(),
		`{"name":"engineering-lead"}`)
	mustCode(t, code, http.StatusCreated, out)

	// Duplicate, different case ⇒ 409 (case-insensitive unique).
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", f.key(),
		`{"name":"Engineering-Lead"}`)
	mustCode(t, code, http.StatusConflict, out)

	// Invalid charset ⇒ 422 with the name field.
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", f.key(),
		`{"name":"bad name!"}`)
	mustCode(t, code, http.StatusUnprocessableEntity, out)
	if p := decodeBody[problemBody](t, out); len(p.Errors) != 1 || p.Errors[0].Pointer != "/name" {
		t.Errorf("problem errors = %+v, want one /name field error", p.Errors)
	}

	// Reserved create (any case) ⇒ 409.
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", f.key(),
		`{"name":"Tenant-Admin"}`)
	mustCode(t, code, http.StatusConflict, out)

	// Rename onto an existing name ⇒ 409 (lower(name) unique index, 23505).
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", f.key(), `{"name":"role-a"}`)
	mustCode(t, code, http.StatusCreated, out)
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", f.key(), `{"name":"role-b"}`)
	mustCode(t, code, http.StatusCreated, out)
	code, out, _ = f.do(t, f.t1, http.MethodPatch, "/admin/v1/roles/role-b", f.key(),
		`{"name":"role-a"}`)
	mustCode(t, code, http.StatusConflict, out)

	// Rename the system role ⇒ 409 (ErrSystemRole, distinct detail).
	code, out, _ = f.do(t, f.t1, http.MethodPatch, "/admin/v1/roles/tenant-admin", f.key(),
		`{"name":"root"}`)
	mustCode(t, code, http.StatusConflict, out)
}

// ---------- I9 assignments ----------

func TestI9Assignments(t *testing.T) {
	f := newFixture(t)

	code, out, _ := f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", f.key(),
		`{"name":"assign-role"}`)
	mustCode(t, code, http.StatusCreated, out)
	roleID := decodeBody[roleEnvelope](t, out).Role.ID

	// Unknown-but-valid uuid ⇒ 404 (seam miss — no stored orphan, F7).
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/assign-role/users", f.key(),
		fmt.Sprintf(`{"user_id":%q}`, uuid.NewString()))
	mustCode(t, code, http.StatusNotFound, out)

	// Invalid uuid in the body ⇒ 422 with /user_id.
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/assign-role/users", f.key(),
		`{"user_id":"not-a-uuid"}`)
	mustCode(t, code, http.StatusUnprocessableEntity, out)
	if p := decodeBody[problemBody](t, out); len(p.Errors) != 1 || p.Errors[0].Pointer != "/user_id" {
		t.Errorf("problem errors = %+v, want one /user_id field error", p.Errors)
	}

	// Duplicate assign ⇒ 409 with 024b's copy.
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/assign-role/users", f.key(),
		fmt.Sprintf(`{"user_id":%q}`, f.active))
	mustCode(t, code, http.StatusNoContent, out)
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/assign-role/users", f.key(),
		fmt.Sprintf(`{"user_id":%q}`, f.active))
	mustCode(t, code, http.StatusConflict, out)
	if p := decodeBody[problemBody](t, out); p.Detail != "That user already has this role." {
		t.Errorf("dup detail = %q, want %q", p.Detail, "That user already has this role.")
	}

	// Group assign + duplicate copy.
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/assign-role/groups", f.key(),
		fmt.Sprintf(`{"group_id":%q}`, f.group))
	mustCode(t, code, http.StatusNoContent, out)
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/assign-role/groups", f.key(),
		fmt.Sprintf(`{"group_id":%q}`, f.group))
	mustCode(t, code, http.StatusConflict, out)
	if p := decodeBody[problemBody](t, out); p.Detail != "That group already has this role." {
		t.Errorf("dup detail = %q, want %q", p.Detail, "That group already has this role.")
	}

	// Unassign ⇒ 204 + audit; repeat ⇒ 404.
	code, out, _ = f.do(t, f.t1, http.MethodDelete,
		"/admin/v1/roles/assign-role/users/"+f.active, f.key(), "")
	mustCode(t, code, http.StatusNoContent, out)
	removed := f.auditRows(t, f.t1, catalog.ActionAssignmentRemoved)
	if len(removed) != 1 {
		t.Fatalf("assignment.removed audit rows = %d, want 1", len(removed))
	}
	assertKeys(t, "assignment.removed", payloadKeys(removed[0].Payload),
		"resource_type", "resource_id", "role", "principal_type", "principal_id")
	code, out, _ = f.do(t, f.t1, http.MethodDelete,
		"/admin/v1/roles/assign-role/users/"+f.active, f.key(), "")
	mustCode(t, code, http.StatusNotFound, out)

	// Re-assign for the cascade check; grant one permission too.
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/assign-role/users", f.key(),
		fmt.Sprintf(`{"user_id":%q}`, f.active))
	mustCode(t, code, http.StatusNoContent, out)
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/assign-role/permissions", f.key(),
		`{"name":"user.read"}`)
	mustCode(t, code, http.StatusNoContent, out)

	// DELETE role ⇒ bindings cascade away; audit carried the pre-delete counts.
	code, out, _ = f.do(t, f.t1, http.MethodDelete, "/admin/v1/roles/assign-role", f.key(), "")
	mustCode(t, code, http.StatusNoContent, out)
	for _, table := range []string{"role_user_assignments", "role_group_assignments", "role_permissions", "roles"} {
		var n int64
		if err := f.sys.QueryRow(context.Background(),
			`SELECT count(*) FROM authz.`+table+` WHERE tenant_id = $1 AND role_id = $2`,
			f.t1, roleID).Scan(&n); err != nil && table != "roles" {
			t.Fatalf("count %s: %v", table, err)
		} else if table != "roles" && n != 0 {
			t.Errorf("%s rows after delete = %d, want 0 (cascade)", table, n)
		}
	}
	delRows := f.auditRows(t, f.t1, catalog.ActionRoleDelete)
	if len(delRows) != 1 {
		t.Fatalf("role.delete audit rows = %d, want 1", len(delRows))
	}
	if got := delRows[0].Payload["user_count"]; got != float64(1) {
		t.Errorf("pre-delete user_count = %v, want 1", got)
	}
	if got := delRows[0].Payload["group_count"]; got != float64(1) {
		t.Errorf("pre-delete group_count = %v, want 1", got)
	}
	if got := delRows[0].Payload["permission_count"]; got != float64(1) {
		t.Errorf("pre-delete permission_count = %v, want 1", got)
	}
}

// ---------- I10 grants ----------

func TestI10Grants(t *testing.T) {
	f := newFixture(t)

	code, out, _ := f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", f.key(),
		`{"name":"grant-role"}`)
	mustCode(t, code, http.StatusCreated, out)

	// Unknown permission addressed as a path segment ⇒ 404 (ErrUnknownPermission).
	code, out, _ = f.do(t, f.t1, http.MethodDelete,
		"/admin/v1/roles/grant-role/permissions/nope.read", f.key(), "")
	mustCode(t, code, http.StatusNotFound, out)

	// Unknown permission inside a create payload ⇒ 422 with /permissions.
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", f.key(),
		`{"name":"bad-perm-role","permissions":["does.not_exist"]}`)
	mustCode(t, code, http.StatusUnprocessableEntity, out)
	if p := decodeBody[problemBody](t, out); len(p.Errors) != 1 || p.Errors[0].Pointer != "/permissions" {
		t.Errorf("problem errors = %+v, want one /permissions field error", p.Errors)
	}

	// Duplicate grant ⇒ 409; revoke ⇒ 204 + audit.
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/grant-role/permissions", f.key(),
		`{"name":"user.read"}`)
	mustCode(t, code, http.StatusNoContent, out)
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/grant-role/permissions", f.key(),
		`{"name":"user.read"}`)
	mustCode(t, code, http.StatusConflict, out)

	code, out, _ = f.do(t, f.t1, http.MethodDelete,
		"/admin/v1/roles/grant-role/permissions/user.read", f.key(), "")
	mustCode(t, code, http.StatusNoContent, out)
	granted := f.auditRows(t, f.t1, catalog.ActionPermissionGranted)
	revoked := f.auditRows(t, f.t1, catalog.ActionPermissionRevoked)
	if len(granted) != 1 || len(revoked) != 1 {
		t.Fatalf("grant/revoke audit rows = %d/%d, want 1/1", len(granted), len(revoked))
	}
	assertKeys(t, "permission.granted", payloadKeys(granted[0].Payload),
		"resource_type", "resource_id", "role", "permission")

	// Revoke again ⇒ 404 (not bound).
	code, out, _ = f.do(t, f.t1, http.MethodDelete,
		"/admin/v1/roles/grant-role/permissions/user.read", f.key(), "")
	mustCode(t, code, http.StatusNotFound, out)
}

// ---------- I11 computed counts ----------

func TestI11Counts(t *testing.T) {
	f := newFixture(t)

	code, out, _ := f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", f.key(),
		`{"name":"count-role","permissions":["user.read","user.write"]}`)
	mustCode(t, code, http.StatusCreated, out)
	if got := decodeBody[roleEnvelope](t, out).Role.PermissionCount; got != 2 {
		t.Fatalf("create response permission_count = %d, want 2", got)
	}
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/count-role/users", f.key(),
		fmt.Sprintf(`{"user_id":%q}`, f.active))
	mustCode(t, code, http.StatusNoContent, out)
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/count-role/groups", f.key(),
		fmt.Sprintf(`{"group_id":%q}`, f.group))
	mustCode(t, code, http.StatusNoContent, out)

	code, out, _ = f.do(t, f.t1, http.MethodGet, "/admin/v1/roles?q=count-role", "", "")
	mustCode(t, code, http.StatusOK, out)
	list := decodeBody[rolesList](t, out)
	if len(list.Roles) != 1 {
		t.Fatalf("list roles = %d, want 1", len(list.Roles))
	}
	if r := list.Roles[0]; r.PermissionCount != 2 || r.UserCount != 1 || r.GroupCount != 1 {
		t.Errorf("list counts = %d/%d/%d, want 2/1/1", r.PermissionCount, r.UserCount, r.GroupCount)
	}
	if list.PolicyVersion < 1 {
		t.Errorf("policy_version = %d, want >= 1", list.PolicyVersion)
	}

	code, out, _ = f.do(t, f.t1, http.MethodGet, "/admin/v1/roles/count-role", "", "")
	mustCode(t, code, http.StatusOK, out)
	detail := decodeBody[detailEnvelope](t, out)
	if r := detail.Role; r.PermissionCount != 2 || r.UserCount != 1 || r.GroupCount != 1 {
		t.Errorf("detail counts = %d/%d/%d, want 2/1/1", r.PermissionCount, r.UserCount, r.GroupCount)
	}
	if len(detail.Permissions) != 2 || len(detail.Users) != 1 || len(detail.Groups) != 1 {
		t.Errorf("detail rows = %d/%d/%d, want 2/1/1",
			len(detail.Permissions), len(detail.Users), len(detail.Groups))
	}
	if u := detail.Users[0]; u.Name != "Ada Lovelace" || u.Missing {
		t.Errorf("detail user = %+v, want Ada Lovelace present", u)
	}
	if g := detail.Groups[0]; g.Name != "Platform" || g.Missing {
		t.Errorf("detail group = %+v, want Platform present", g)
	}
}

// ---------- I12 policy_version on every read endpoint (036a §6 item 22) ----------

func TestI12PolicyVersionOnReads(t *testing.T) {
	f := newFixture(t)

	// One mutation moves the version off the seeded v1, so a constant-1
	// regression on any endpoint cannot satisfy the equality below.
	code, out, _ := f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", f.key(),
		`{"name":"ver-role"}`)
	mustCode(t, code, http.StatusCreated, out)
	want := f.policyVersion(t, f.t1)
	if want < 2 {
		t.Fatalf("policy_state.version = %d, want >= 2 after a mutation", want)
	}

	code, out, _ = f.do(t, f.t1, http.MethodGet, "/admin/v1/roles", "", "")
	mustCode(t, code, http.StatusOK, out)
	if list := decodeBody[rolesList](t, out); list.PolicyVersion != want {
		t.Errorf("roles list policy_version = %d, want %d (policy_state.version)", list.PolicyVersion, want)
	}

	code, out, _ = f.do(t, f.t1, http.MethodGet, "/admin/v1/roles/ver-role", "", "")
	mustCode(t, code, http.StatusOK, out)
	if d := decodeBody[detailEnvelope](t, out); d.PolicyVersion != want {
		t.Errorf("role detail policy_version = %d, want %d (policy_state.version)", d.PolicyVersion, want)
	}

	code, out, _ = f.do(t, f.t1, http.MethodGet, "/admin/v1/permissions", "", "")
	mustCode(t, code, http.StatusOK, out)
	if p := decodeBody[rolesListPermissions](t, out); p.PolicyVersion != want {
		t.Errorf("permissions policy_version = %d, want %d (policy_state.version)", p.PolicyVersion, want)
	}
}

// ---------- tenant read isolation (extra coverage beyond the I-list) ----------

func TestTenantReadIsolation(t *testing.T) {
	f := newFixture(t)

	// t1 (seeded) sees the 25 system permissions.
	code, out, _ := f.do(t, f.t1, http.MethodGet, "/admin/v1/permissions", "", "")
	mustCode(t, code, http.StatusOK, out)
	if perms := decodeBody[rolesListPermissions](t, out); perms.Total != 25 {
		t.Fatalf("t1 permissions total = %d, want 25", perms.Total)
	}

	// t2 (unseeded) sees an empty catalog and no roles.
	code, out, _ = f.do(t, f.t2, http.MethodGet, "/admin/v1/permissions", "", "")
	mustCode(t, code, http.StatusOK, out)
	if perms := decodeBody[rolesListPermissions](t, out); perms.Total != 0 || len(perms.Permissions) != 0 {
		t.Fatalf("t2 permissions = %+v, want empty", perms)
	}
	code, out, _ = f.do(t, f.t2, http.MethodGet, "/admin/v1/roles", "", "")
	mustCode(t, code, http.StatusOK, out)
	if list := decodeBody[rolesList](t, out); list.Total != 0 {
		t.Fatalf("t2 roles total = %d, want 0", list.Total)
	}
}

type rolesListPermissions struct {
	Permissions []struct {
		Name     string `json:"name"`
		IsSystem bool   `json:"is_system"`
		BoundTo  int64  `json:"bound_to"`
	} `json:"permissions"`
	Total         int64 `json:"total"`
	PolicyVersion int64 `json:"policy_version"`
}

// ---------- I13 seam through the API ----------

func TestI13SeamThroughAPI(t *testing.T) {
	f := newFixture(t)

	code, out, _ := f.do(t, f.t1, http.MethodPost, "/admin/v1/roles", f.key(),
		`{"name":"seam-role"}`)
	mustCode(t, code, http.StatusCreated, out)

	// A user the seam does not know (deactivated/never active) ⇒ 404.
	temp := uuid.NewString()
	f.seam.addUser(f.t1, temp, "Temp User")
	f.seam.deactivate(f.t1, temp)
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/seam-role/users", f.key(),
		fmt.Sprintf(`{"user_id":%q}`, temp))
	mustCode(t, code, http.StatusNotFound, out)

	// Assign the active user ⇒ 204; detail renders name + present.
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/seam-role/users", f.key(),
		fmt.Sprintf(`{"user_id":%q}`, f.active))
	mustCode(t, code, http.StatusNoContent, out)

	// Deactivate AFTER assignment ⇒ detail marks missing:true, name "".
	f.seam.deactivate(f.t1, f.active)
	code, out, _ = f.do(t, f.t1, http.MethodGet, "/admin/v1/roles/seam-role", "", "")
	mustCode(t, code, http.StatusOK, out)
	detail := decodeBody[detailEnvelope](t, out)
	if len(detail.Users) != 1 {
		t.Fatalf("detail users = %d, want 1", len(detail.Users))
	}
	if u := detail.Users[0]; !u.Missing || u.Name != "" || u.ID != f.active {
		t.Errorf("detail user = %+v, want id=%s missing=true name=\"\"", u, f.active)
	}

	// The same for a group: assign, deactivate, detail marks missing.
	code, out, _ = f.do(t, f.t1, http.MethodPost, "/admin/v1/roles/seam-role/groups", f.key(),
		fmt.Sprintf(`{"group_id":%q}`, f.group))
	mustCode(t, code, http.StatusNoContent, out)
	f.seam.deactivate(f.t1, f.group)
	code, out, _ = f.do(t, f.t1, http.MethodGet, "/admin/v1/roles/seam-role", "", "")
	mustCode(t, code, http.StatusOK, out)
	detail = decodeBody[detailEnvelope](t, out)
	if len(detail.Groups) != 1 {
		t.Fatalf("detail groups = %d, want 1", len(detail.Groups))
	}
	if g := detail.Groups[0]; !g.Missing || g.Name != "" {
		t.Errorf("detail group = %+v, want missing=true name=\"\"", g)
	}
}
