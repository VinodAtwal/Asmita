//go:build integration

package main

import (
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
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/directory"
	"github.com/VinodAtwal/Asmita/modules/gateway"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// End-to-end admin CRUD proof (012 §5.2): the real composition — tenant_app
// request pool + the real audit recorder seam — driven over HTTP. Lives in
// cmd/asmita because only the composition root may import both modules.

// TestMain registers the shipped password hashers once per test binary. main()
// does this at startup (main.go:48) but TestMain is not run in tests, so
// credential-creating flows would otherwise deny-closed with 500.
func TestMain(m *testing.M) {
	if err := directory.RegisterHashersFromEnv(); err != nil {
		fmt.Fprintln(os.Stderr, "register password hashers:", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

type adminEnv struct {
	srv   http.Handler
	sys   *pgxpool.Pool
	owner *pgxpool.Pool
	tid   string
}

func newAdminEnv(t *testing.T) adminEnv {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
	}
	// Mirror the production per-pool logins (014 §3.6, Q2=C): tenant_app for the
	// request path, system_batch for the seeding/cleanup pool, each falling back
	// to DATABASE_URL when the login-role DSNs are unset. owner stays the
	// superuser DSN: it is the audit read path (audit grants no SELECT to
	// system_batch or the request path) and the verification pool.
	sysDSN := os.Getenv("SYSTEM_DATABASE_URL")
	if sysDSN == "" {
		sysDSN = dsn
	}
	tenantDSN := os.Getenv("TENANT_DATABASE_URL")
	if tenantDSN == "" {
		tenantDSN = dsn
	}
	ctx := context.Background()
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	t.Cleanup(owner.Close)
	tenantPool, err := tenancy.NewTenantPool(ctx, tenantDSN)
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(tenantPool.Close)
	sys, err := tenancy.NewSystemPool(ctx, sysDSN)
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(sys.Close)

	tid := uuid.NewString()
	if _, err := sys.Exec(ctx, `INSERT INTO directory.tenants (id, name, region, slug)
		VALUES ($1, $2, 'r1', $3) ON CONFLICT (id) DO NOTHING`, tid, "tenant-"+tid[:8], "t-"+strings.ReplaceAll(tid, "-", "")); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM directory.outbox WHERE tenant_id = $1`,
			`DELETE FROM directory.memberships WHERE tenant_id = $1`,
			`DELETE FROM directory.credentials WHERE tenant_id = $1`,
			`DELETE FROM directory.identifiers WHERE tenant_id = $1`,
			`DELETE FROM directory.groups WHERE tenant_id = $1`,
			`DELETE FROM directory.users WHERE tenant_id = $1`,
			`DELETE FROM directory.idempotency_keys WHERE tenant_id = $1`,
			`DELETE FROM directory.schema_config WHERE tenant_id = $1`,
			`DELETE FROM directory.schema_versions WHERE tenant_id = $1`,
			`DELETE FROM directory.tenants WHERE id::text = $1`,
		} {
			if _, err := sys.Exec(context.Background(), q, tid); err != nil {
				t.Logf("cleanup %q: %v", q, err)
			}
		}
	})

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	auditStore := audit.NewStore(owner)
	routes := directory.AdminRoutes(directory.AdminConfig{TenantID: tid, Region: "r1"}, tenantPool, sys, auditStore, nil, log)
	srv := gateway.NewRouter(log, gwycontract.NewRegistry(), testPEP(tenancy.Tenant{ID: tid, Region: "r1"}), routes...)
	return adminEnv{srv: srv, sys: sys, owner: owner, tid: tid}
}

func (e adminEnv) do(method, path, key, body string) *httptest.ResponseRecorder {
	return e.doH(method, path, key, body, nil)
}

func (e adminEnv) doH(method, path, key, body string, headers map[string]string) *httptest.ResponseRecorder {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	return rec
}

func (e adminEnv) count(t *testing.T, table, col, val string) int {
	t.Helper()
	var n int
	q := fmt.Sprintf("SELECT count(*) FROM %s WHERE %s = $1", table, col)
	if err := e.owner.QueryRow(context.Background(), q, val).Scan(&n); err != nil {
		t.Fatalf("count %s.%s: %v", table, col, err)
	}
	return n
}

func (e adminEnv) createUser(t *testing.T, email string) string {
	t.Helper()
	key := uuid.NewString()
	body := fmt.Sprintf(`{"email":%q,"name":"Test User"}`, email)
	rec := e.do(http.MethodPost, "/admin/v1/users", key, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create user status=%d body=%s", rec.Code, rec.Body.String())
	}
	var u struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil || u.ID == "" {
		t.Fatalf("create user id: %v body=%s", err, rec.Body.String())
	}
	return u.ID
}

func TestCreateUserLineage(t *testing.T) {
	e := newAdminEnv(t)
	email := "lineage-" + uuid.NewString()[:8] + "@example.com"
	key := uuid.NewString()
	body := fmt.Sprintf(`{"email":%q,"name":"Test User"}`, email)
	rec := e.do(http.MethodPost, "/admin/v1/users", key, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var u struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &u)

	if n := e.count(t, "directory.users", "id", u.ID); n != 1 {
		t.Errorf("users=%d, want 1", n)
	}
	if n := e.count(t, "audit.audit_log", "subject", u.ID); n != 1 {
		t.Errorf("audit rows=%d, want 1", n)
	}
	if n := e.count(t, "directory.idempotency_keys", "key", key); n != 1 {
		t.Errorf("idempotency rows=%d, want 1", n)
	}
	var payload string
	if err := e.owner.QueryRow(context.Background(),
		`SELECT payload::text FROM audit.audit_log WHERE subject = $1`, u.ID).Scan(&payload); err != nil {
		t.Fatalf("read payload: %v", err)
	}
	if strings.Contains(payload, email) {
		t.Errorf("audit payload leaked email: %s", payload)
	}
	if !strings.Contains(payload, "user.create") || !strings.Contains(payload, "resource_type") {
		t.Errorf("audit payload shape unexpected: %s", payload)
	}
}

func TestReplayByteIdentical(t *testing.T) {
	e := newAdminEnv(t)
	email := "replay-" + uuid.NewString()[:8] + "@example.com"
	key := uuid.NewString()
	body := fmt.Sprintf(`{"email":%q,"name":"Replay"}`, email)
	first := e.do(http.MethodPost, "/admin/v1/users", key, body)
	second := e.do(http.MethodPost, "/admin/v1/users", key, body)
	if first.Code != http.StatusCreated || second.Code != http.StatusCreated {
		t.Fatalf("codes first=%d second=%d", first.Code, second.Code)
	}
	if first.Body.String() != second.Body.String() {
		t.Errorf("replay body differs:\n%s\n%s", first.Body.String(), second.Body.String())
	}
	if n := e.count(t, "directory.users", "email", email); n != 1 {
		t.Errorf("users=%d after replay, want 1", n)
	}
}

func TestKeyReuseConflict(t *testing.T) {
	e := newAdminEnv(t)
	key := uuid.NewString()
	first := e.do(http.MethodPost, "/admin/v1/users", key,
		fmt.Sprintf(`{"email":"a-%s@example.com","name":"A"}`, uuid.NewString()[:8]))
	if first.Code != http.StatusCreated {
		t.Fatalf("first status=%d", first.Code)
	}
	second := e.do(http.MethodPost, "/admin/v1/users", key,
		fmt.Sprintf(`{"email":"b-%s@example.com","name":"B"}`, uuid.NewString()[:8]))
	if second.Code != http.StatusConflict {
		t.Fatalf("reuse status=%d body=%s, want 409", second.Code, second.Body.String())
	}
	if !strings.Contains(second.Body.String(), "idempotency_key_reuse") {
		t.Errorf("reuse code: %s", second.Body.String())
	}
}

func TestMissingIdempotencyKey(t *testing.T) {
	e := newAdminEnv(t)
	rec := e.do(http.MethodPost, "/admin/v1/users", "", `{"email":"x@example.com","name":"X"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want 400", rec.Code)
	}
}

func TestConcurrentIdenticalRequests(t *testing.T) {
	e := newAdminEnv(t)
	email := "conc-" + uuid.NewString()[:8] + "@example.com"
	key := uuid.NewString()
	body := fmt.Sprintf(`{"email":%q,"name":"Conc"}`, email)

	const n = 8
	var wg sync.WaitGroup
	codes := make([]int, n)
	bodies := make([]string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rec := e.do(http.MethodPost, "/admin/v1/users", key, body)
			codes[i] = rec.Code
			bodies[i] = rec.Body.String()
		}(i)
	}
	wg.Wait()

	for i := 0; i < n; i++ {
		if codes[i] != http.StatusCreated {
			t.Errorf("request %d status=%d", i, codes[i])
		}
	}
	if nUsers := e.count(t, "directory.users", "email", email); nUsers != 1 {
		t.Errorf("users=%d, want exactly 1", nUsers)
	}
	uid := firstID(t, bodies[0])
	if nAudit := e.count(t, "audit.audit_log", "subject", uid); nAudit != 1 {
		t.Errorf("audit rows=%d, want exactly 1", nAudit)
	}
}

func firstID(t *testing.T, body string) string {
	t.Helper()
	var u struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(body), &u); err != nil {
		t.Fatalf("parse id: %v (%s)", err, body)
	}
	return u.ID
}

func TestUserPatchAndDelete(t *testing.T) {
	e := newAdminEnv(t)
	id := e.createUser(t, "patch-"+uuid.NewString()[:8]+"@example.com")

	rec := e.do(http.MethodPatch, "/admin/v1/users/"+id, uuid.NewString(), `{"name":"Renamed"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Renamed") {
		t.Errorf("patch body=%s", rec.Body.String())
	}
	if n := e.count(t, "audit.audit_log", "subject", id); n != 2 { // create + update
		t.Errorf("audit rows=%d, want 2", n)
	}

	del := e.do(http.MethodDelete, "/admin/v1/users/"+id, uuid.NewString(), "")
	if del.Code != http.StatusOK || !strings.Contains(del.Body.String(), `"status":"deleted"`) {
		t.Fatalf("delete status=%d body=%s", del.Code, del.Body.String())
	}
	// GET after DELETE returns the deleted representation.
	get := e.do(http.MethodGet, "/admin/v1/users/"+id, "", "")
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), `"status":"deleted"`) {
		t.Errorf("get-after-delete status=%d body=%s", get.Code, get.Body.String())
	}
	// Second DELETE is idempotent (no third audit row).
	_ = e.do(http.MethodDelete, "/admin/v1/users/"+id, uuid.NewString(), "")
	if n := e.count(t, "audit.audit_log", "subject", id); n != 3 { // create + update + delete
		t.Errorf("audit rows after re-delete=%d, want 3", n)
	}

	// Deleted user is excluded from list.
	list := e.do(http.MethodGet, "/admin/v1/users?limit=200", "", "")
	if strings.Contains(list.Body.String(), `"id":"`+id+`"`) {
		t.Errorf("deleted user still listed")
	}
}

func TestGroupAndMembership(t *testing.T) {
	e := newAdminEnv(t)
	id := e.createUser(t, "member-"+uuid.NewString()[:8]+"@example.com")

	rec := e.do(http.MethodPost, "/admin/v1/groups", uuid.NewString(), `{"name":"admins"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("group create status=%d body=%s", rec.Code, rec.Body.String())
	}
	gid := firstID(t, rec.Body.String())

	dup := e.do(http.MethodPost, "/admin/v1/groups", uuid.NewString(), `{"name":"admins"}`)
	if dup.Code != http.StatusConflict {
		t.Errorf("duplicate group status=%d, want 409", dup.Code)
	}

	add := e.do(http.MethodPost, "/admin/v1/groups/"+gid+"/members", uuid.NewString(), fmt.Sprintf(`{"user_id":%q}`, id))
	if add.Code != http.StatusCreated {
		t.Fatalf("add member status=%d body=%s", add.Code, add.Body.String())
	}
	members := e.do(http.MethodGet, "/admin/v1/groups/"+gid+"/members", "", "")
	if !strings.Contains(members.Body.String(), id) {
		t.Errorf("members list missing user: %s", members.Body.String())
	}
	rev := e.do(http.MethodDelete, "/admin/v1/groups/"+gid+"/members/"+id, uuid.NewString(), "")
	if rev.Code != http.StatusOK {
		t.Fatalf("revoke status=%d body=%s", rev.Code, rev.Body.String())
	}
	members = e.do(http.MethodGet, "/admin/v1/groups/"+gid+"/members", "", "")
	if strings.Contains(members.Body.String(), id) {
		t.Errorf("revoked member still listed: %s", members.Body.String())
	}
}

func TestAttributeSchemaPublish(t *testing.T) {
	e := newAdminEnv(t)
	bad := e.do(http.MethodPost, "/admin/v1/attribute-schema", uuid.NewString(), `{"spec":{"attributes":[]}}`)
	if bad.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid spec status=%d body=%s, want 422", bad.Code, bad.Body.String())
	}
	spec := `{"attributes":[{"name":"department","bag":"user_metadata","kind":"string","writable_by":"admin"}]}`
	body := fmt.Sprintf(`{"spec":%s}`, spec)
	ok := e.do(http.MethodPost, "/admin/v1/attribute-schema", uuid.NewString(), body)
	if ok.Code != http.StatusCreated {
		t.Fatalf("publish status=%d body=%s", ok.Code, ok.Body.String())
	}
	list := e.do(http.MethodGet, "/admin/v1/attribute-schema", "", "")
	if !strings.Contains(list.Body.String(), `"version":1`) {
		t.Errorf("schema list=%s", list.Body.String())
	}
	// Now a metadata write validates against the active schema; unknown attr 422.
	unknown := e.do(http.MethodPost, "/admin/v1/users", uuid.NewString(),
		fmt.Sprintf(`{"email":"m-%s@example.com","name":"M","user_metadata":{"nope":"x"}}`, uuid.NewString()[:8]))
	if unknown.Code != http.StatusUnprocessableEntity {
		t.Errorf("unknown attribute status=%d body=%s, want 422", unknown.Code, unknown.Body.String())
	}
	good := e.do(http.MethodPost, "/admin/v1/users", uuid.NewString(),
		fmt.Sprintf(`{"email":"m-%s@example.com","name":"M","user_metadata":{"department":"eng"}}`, uuid.NewString()[:8]))
	if good.Code != http.StatusCreated {
		t.Errorf("valid metadata status=%d body=%s", good.Code, good.Body.String())
	}
}

func TestCreateUserWithCredentials(t *testing.T) {
	e := newAdminEnv(t)
	uname := "cred" + uuid.NewString()[:8]
	body := fmt.Sprintf(`{"email":"c-%s@example.com","name":"C","username":%q,"password":"correct-horse-battery-staple"}`,
		uuid.NewString()[:8], uname)
	rec := e.do(http.MethodPost, "/admin/v1/users", uuid.NewString(), body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	uid := firstID(t, rec.Body.String())
	// 032ea §5: the shared create spine always writes the email identifier and
	// adds the username one when supplied, so the admin path and self-service
	// registration agree on what an account is addressable by.
	if n := e.count(t, "directory.identifiers", "user_id", uid); n != 2 {
		t.Errorf("identifiers=%d, want 2 (email + username)", n)
	}
	if n := e.count(t, "directory.credentials", "user_id", uid); n != 1 {
		t.Errorf("credentials=%d, want 1", n)
	}
}

func TestCrossTenantInvisible(t *testing.T) {
	e := newAdminEnv(t)
	other := newAdminEnv(t)
	id := e.createUser(t, "iso-"+uuid.NewString()[:8]+"@example.com")
	rec := other.do(http.MethodGet, "/admin/v1/users/"+id, "", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant get status=%d body=%s, want 404", rec.Code, rec.Body.String())
	}
}

// TestHeaderTenantSpoofIgnored proves D008 §6 row 2 / 014 §3.7: the admin API
// takes tenant identity only from the server-side AdminConfig, never from
// client-supplied headers or query parameters. A created row must carry the env
// tenant even when the caller spoofs a foreign one.
func TestHeaderTenantSpoofIgnored(t *testing.T) {
	e := newAdminEnv(t)
	foreign := uuid.NewString()
	email := "spoof-" + uuid.NewString()[:8] + "@example.com"
	rec := e.doH(http.MethodPost, "/admin/v1/users?tenant_id="+foreign, uuid.NewString(),
		fmt.Sprintf(`{"email":%q,"name":"Spoof"}`, email),
		map[string]string{"X-Tenant-ID": foreign, "tenant": foreign})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	uid := firstID(t, rec.Body.String())
	var got string
	if err := e.owner.QueryRow(context.Background(),
		`SELECT tenant_id FROM directory.users WHERE id = $1`, uid).Scan(&got); err != nil {
		t.Fatalf("read tenant_id: %v", err)
	}
	if got != e.tid {
		t.Fatalf("created row tenant_id=%q, want env tenant %q (spoof must be ignored)", got, e.tid)
	}
}
