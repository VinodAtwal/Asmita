//go:build integration

// 034b §4 I5 — the stub leg of the success funnel: the dev-only login stub
// completes a pending request through the ONE seam (handler.go →
// SetAuthRequestAuthorized), so a stub login writes exactly one
// authn.login.succeeded audit row with its paired authn.v1.login.succeeded
// fact, and a replayed POST writes no second row. The stub passes acr=""
// (034b C2b-10), so no acr value is asserted here.
package loginstub

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditstore "github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// stubEnv is the I5 harness: the three pools, a fresh tenant, a pending auth
// request, and the REAL opstorage wired as the stub's Authorizer (the funnel
// hook lives inside it).
type stubEnv struct {
	handler http.Handler
	tenant  tenancy.Tenant
	owner   *pgxpool.Pool
	sysPool *pgxpool.Pool
	id      string
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newStubEnv(t *testing.T) *stubEnv {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	ctx := context.Background()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
	}
	tenantDSN := os.Getenv("TENANT_DATABASE_URL")
	if tenantDSN == "" {
		tenantDSN = dsn
	}
	sysDSN := os.Getenv("SYSTEM_DATABASE_URL")
	if sysDSN == "" {
		sysDSN = dsn
	}

	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	tenantPool, err := tenancy.NewTenantPool(ctx, tenantDSN)
	if err != nil {
		owner.Close()
		t.Fatalf("tenant pool: %v", err)
	}
	sysPool, err := tenancy.NewSystemPool(ctx, sysDSN)
	if err != nil {
		owner.Close()
		tenantPool.Close()
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(func() { owner.Close(); tenantPool.Close(); sysPool.Close() })

	tenant := tenancy.Tenant{ID: uuid.NewString(), Region: "local"}
	id := uuid.NewString()
	if _, err := sysPool.Exec(ctx, `
		INSERT INTO authn.auth_requests
			(tenant_id, region, id, client_id, scopes, response_type, redirect_uri, expires_at)
		VALUES ($1,$2,$3,'stub-spa','{openid}','code','https://client.test/cb',
		        now() + interval '10 minutes')`,
		tenant.ID, tenant.Region, id); err != nil {
		t.Fatalf("seed auth request: %v", err)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM authn.outbox WHERE tenant_id = $1`,
			`DELETE FROM authn.sessions WHERE tenant_id = $1`,
			`DELETE FROM authn.auth_requests WHERE tenant_id = $1`,
		} {
			if _, err := sysPool.Exec(ctx, q, tenant.ID); err != nil {
				t.Logf("cleanup: %v", err)
			}
		}
	})

	audit := auditstore.NewStore(tenantPool)
	st := opstorage.New(opstorage.Config{
		AccessTokenTTL: 15 * time.Minute, RefreshTokenTTL: 720 * time.Hour,
	}, opstorage.Deps{
		Pool: tenantPool, Audit: audit, Log: discardLogger(),
		Outbox:   outbox.NewStore(sysPool),
		Sessions: session.New(tenantPool, audit, nil, nil, nil),
	})
	return &stubEnv{
		handler: Handler(Deps{
			Authorizer: st,
			Callback:   func(context.Context, string) string { return "https://client.test/cb" },
			Subject:    "stub-subject",
			Log:        discardLogger(),
		}),
		tenant: tenant, owner: owner, sysPool: sysPool, id: id,
	}
}

// post drives the stub's submit path the way a browser would.
func (e *stubEnv) post(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	form := "authRequestID=" + e.id
	req := httptest.NewRequest(http.MethodPost, "/login?authRequestID="+e.id, strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(issuer.WithTenant(req.Context(), e.tenant, "acme"))
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

// countAudit counts one action for the env's tenant (owner pool — audit_log
// carries no RLS; the login roles hold INSERT only).
func (e *stubEnv) countAudit(t *testing.T, query string, args ...any) int {
	t.Helper()
	all := append([]any{e.tenant.ID}, args...)
	var n int
	if err := e.owner.QueryRow(context.Background(), query, all...).Scan(&n); err != nil {
		t.Fatalf("count audit: %v", err)
	}
	return n
}

// TestStubLoginWritesFunnelRow is 034b §4 I5's stub leg: one POST → the ONE
// hook → exactly one succeeded row with its audit twin and one session; a
// replayed POST is refused and writes nothing new.
func TestStubLoginWritesFunnelRow(t *testing.T) {
	e := newStubEnv(t)

	rec := e.post(t)
	if rec.Code != http.StatusFound {
		t.Fatalf("stub submit = %d, want 302: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "https://client.test/cb" {
		t.Errorf("callback = %q, want the configured callback", got)
	}

	// Exactly one funnel row, paired with its fact (SH-D2), amr [pwd] + aal 1.
	const q = `SELECT count(*) FROM audit.audit_log
	           WHERE tenant_id = $1 AND action = 'authn.login.succeeded'`
	if n := e.countAudit(t, q); n != 1 {
		t.Fatalf("authn.login.succeeded rows = %d, want exactly 1", n)
	}
	var pairs int
	if err := e.owner.QueryRow(context.Background(),
		`SELECT count(*) FROM authn.outbox o
		   JOIN audit.audit_log a ON a.id = o.event_id
		  WHERE o.tenant_id = $1 AND o.subject = 'authn.v1.login.succeeded'`,
		e.tenant.ID).Scan(&pairs); err != nil {
		t.Fatalf("pair count: %v", err)
	}
	if pairs != 1 {
		t.Fatalf("paired facts = %d, want exactly 1", pairs)
	}
	var payload []byte
	if err := e.sysPool.QueryRow(context.Background(),
		`SELECT payload FROM authn.outbox
		  WHERE tenant_id = $1 AND subject = 'authn.v1.login.succeeded'`,
		e.tenant.ID).Scan(&payload); err != nil {
		t.Fatalf("fact payload: %v", err)
	}
	// jsonb normalises spacing — decode, never substring-match.
	var got map[string]any
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatalf("decode fact payload: %v", err)
	}
	if got["client_id"] != "stub-spa" {
		t.Errorf("client_id = %v, want stub-spa", got["client_id"])
	}
	if aal, ok := got["aal"].(float64); !ok || aal != 1 {
		t.Errorf("aal = %v, want 1", got["aal"])
	}
	amr, _ := got["amr"].([]any)
	if len(amr) != 1 || amr[0] != "pwd" {
		t.Errorf("amr = %v, want [pwd]", got["amr"])
	}
	// C2b-10: the stub passes acr="", so the key exists but is empty — never
	// assert a pair VALUE on this leg.
	if got["acr"] != "" {
		t.Errorf("stub fact acr = %v, want \"\" (C2b-10)", got["acr"])
	}

	// The session exists and the request is done.
	var sessions int
	if err := e.sysPool.QueryRow(context.Background(),
		`SELECT count(*) FROM authn.sessions WHERE tenant_id = $1`,
		e.tenant.ID).Scan(&sessions); err != nil {
		t.Fatalf("sessions: %v", err)
	}
	if sessions != 1 {
		t.Fatalf("sessions = %d, want 1", sessions)
	}

	// A replayed POST is refused (NOT done anymore) and writes no second row.
	rec = e.post(t)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("replayed submit = %d, want 400", rec.Code)
	}
	if n := e.countAudit(t, q); n != 1 {
		t.Fatalf("after replay authn.login.succeeded rows = %d, want 1", n)
	}
}
