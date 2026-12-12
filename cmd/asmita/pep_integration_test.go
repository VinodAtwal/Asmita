//go:build integration

package main

// M3.3 PEP enforcement proofs (036c §4): I1–I12 drive the REAL composition —
// session-cookie principal + PG PDP + the classified route table — through the
// gateway router. The env is the `o.pep` build in authn_integration_test.go
// (steps 1–6: env pair + authz routes, catalog seed, real checker, real
// resolver, first-admin A6 session + tenant-admin grant); this file only
// drives HTTP and reads the store.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/VinodAtwal/Asmita/libs/cache"
	"github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authz"
	authzcontract "github.com/VinodAtwal/Asmita/modules/authz/contract"
	"github.com/VinodAtwal/Asmita/modules/directory"
	"github.com/VinodAtwal/Asmita/modules/gateway"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// ---- helpers ----

// adminHeaders returns what every admin-API call needs: the first-admin
// session cookie (§4 step 6), the JSON content type, and the idempotency key —
// a parameter because I10 must present the SAME key twice.
func (e *oidcEnv) adminHeaders(idemKey string) map[string]string {
	return map[string]string{
		"Cookie":          e.adminCookie.Name + "=" + e.adminCookie.Value,
		"Content-Type":    "application/json",
		"Idempotency-Key": idemKey,
	}
}

// adminDo drives the admin API through h with a JSON body — oidcEnv.do only
// encodes forms, and the admin surface takes JSON. h is a parameter so I4/I12
// run the same request against rebuilt routers (mutated checkers).
func adminDo(h http.Handler, method, path string, hdr map[string]string, body string) *httptest.ResponseRecorder {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	req.Host = "id.test"
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// rebuildPEP rebuilds the router over the env's CLEAN production route table
// with a mutated PEP config — I4's PDP-down branches and I12's 1ns checker
// never touch the shared env's router.
func rebuildPEP(t *testing.T, e *oidcEnv, cfg *gateway.PEPConfig) http.Handler {
	t.Helper()
	return gateway.NewRouter(testLog(), gwycontract.NewRegistry(), cfg, e.routes...)
}

// pepCfgCopy shallow-copies the env's PEP config so a Checker mutation never
// leaks into the shared env.
func pepCfgCopy(e *oidcEnv) *gateway.PEPConfig {
	c := *e.pepCfg
	return &c
}

// logSince returns only the log lines appended after mark — the shared
// capturing buffer accumulates across subtests, so a deny from an earlier
// subtest can never satisfy a later assertion.
func logSince(buf *bytes.Buffer, mark int) string {
	return buf.String()[mark:]
}

// downChecker is I4(b): the PDP seam is present but every Check faults.
type downChecker struct{}

func (downChecker) Check(context.Context, authzcontract.Principal, string, authzcontract.Resource) (authzcontract.Decision, error) {
	return authzcontract.Decision{}, errors.New("pdp down")
}

// realChecker builds a REAL PG checker directly through the constructor — the
// exact wireAuthzChecker construction (authz.go:88-90) MINUS the named-factory
// registry (036b I10 pins "no other test calls wireAuthzChecker"). Every call
// opens a FRESH decision cache so timeout-denies cannot leak across branches.
func realChecker(t *testing.T, e *oidcEnv, timeout, ttl time.Duration) authzcontract.Checker {
	t.Helper()
	c, err := cache.Open(context.Background(), cache.DefaultName, cache.Config{Log: testLog()})
	if err != nil {
		t.Fatalf("fresh checker cache: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return authz.NewPGChecker(authz.CheckerConfig{Timeout: timeout, CacheTTL: ttl},
		authz.CheckerDeps{
			TenantPool: e.tenantPool, Audit: audit.NewStore(e.owner), Log: testLog(),
			Members: directory.NewMembershipReader(e.tenantPool), Cache: c,
		})
}

// pepGated is the 036c §3.4 classification contract — 19 directory + 12 authz
// rows, keyed "METHOD path". I11 proves the routers' registrations ⇄ this
// table ⇄ authz.BuiltinPermissions.
var pepGated = map[string]string{
	"POST /admin/v1/users":        "user.write",
	"GET /admin/v1/users":         "user.read",
	"GET /admin/v1/users/{id}":    "user.read",
	"PATCH /admin/v1/users/{id}":  "user.write",
	"DELETE /admin/v1/users/{id}": "user.delete",

	"POST /admin/v1/groups":                         "group.write",
	"GET /admin/v1/groups":                          "group.read",
	"GET /admin/v1/groups/{id}":                     "group.read",
	"PATCH /admin/v1/groups/{id}":                   "group.write",
	"DELETE /admin/v1/groups/{id}":                  "group.delete",
	"POST /admin/v1/groups/{id}/members":            "group.write",
	"GET /admin/v1/groups/{id}/members":             "group.read",
	"DELETE /admin/v1/groups/{id}/members/{userID}": "group.write",

	"POST /admin/v1/attribute-schema":          "attribute_schema.write",
	"GET /admin/v1/attribute-schema":           "attribute_schema.read",
	"GET /admin/v1/attribute-schema/{version}": "attribute_schema.read",

	"PUT /admin/v1/tenant-config":        "tenant_config.write",
	"GET /admin/v1/tenant-config":        "tenant_config.read",
	"GET /admin/v1/tenant-config/export": "tenant_config.read",

	"GET /admin/v1/roles":                              "role.read",
	"POST /admin/v1/roles":                             "role.write",
	"GET /admin/v1/roles/{role}":                       "role.read",
	"PATCH /admin/v1/roles/{role}":                     "role.write",
	"DELETE /admin/v1/roles/{role}":                    "role.delete",
	"POST /admin/v1/roles/{role}/permissions":          "role.write",
	"DELETE /admin/v1/roles/{role}/permissions/{name}": "role.write",
	"POST /admin/v1/roles/{role}/users":                "role.write",
	"DELETE /admin/v1/roles/{role}/users/{userID}":     "role.write",
	"POST /admin/v1/roles/{role}/groups":               "role.write",
	"DELETE /admin/v1/roles/{role}/groups/{groupID}":   "role.write",
	"GET /admin/v1/permissions":                        "permission.read",
}

// pepExempt is the exact exempt set of §3.4 (path mode — the test default).
// The health rows live inside NewRouter; the asset + authn rows come from
// uiRoutes()/OPRoutes in the env build.
var pepExempt = []string{
	"GET /healthz", "GET /readyz", "GET /health/details",
	"GET /assets/*", "HEAD /assets/*",
	"GET /t/{tenant}/*", "POST /t/{tenant}/*",
}

// pepEnvOpts is the shared enforcement env: the production posture (wireConfig,
// no login stub), the directory admin API mounted (the 19 gated rows), the
// 036c pep build, a capturing log (I2/I4 assert the deny log), and the two
// I7/I8 fixture routes injected into the SERVED router only.
func pepEnvOpts(logOut io.Writer) oidcEnvOpts {
	return oidcEnvOpts{
		wireConfig: true, loginStub: false, admin: true, pep: true,
		logOut: logOut,
		extraRoutes: []gwycontract.Route{
			{Method: http.MethodGet, Path: "/it/unclassified",
				Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusOK)
				})},
			{Method: http.MethodGet, Path: "/it/both", Permission: "user.read", Exempt: true,
				Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusOK)
				})},
		},
	}
}

// ---- I1–I10: one shared enforcement env ----

func TestPEPGatewayEnforcement(t *testing.T) {
	var logs bytes.Buffer
	e := newOIDCEnvOpts(t, pepEnvOpts(&logs))

	t.Run("I1 no principal", func(t *testing.T) {
		rec := adminDo(e.srv, http.MethodGet, "/admin/v1/users", nil, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status=%d, want 401 body=%s", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
			t.Errorf("Content-Type=%q, want application/problem+json", ct)
		}
		if wa := rec.Header().Get("WWW-Authenticate"); wa != `Bearer realm="asmita"` {
			t.Errorf("WWW-Authenticate=%q", wa)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `"code":"unauthenticated"`) {
			t.Errorf("body missing unauthenticated code: %s", body)
		}
		if strings.Contains(body, "email") || strings.Contains(body, `"users"`) {
			t.Errorf("deny body carries user data: %s", body)
		}
	})

	t.Run("I2 session without a role", func(t *testing.T) {
		mark := logs.Len()
		email := "pep-plain-" + uuid.NewString()[:8] + "@example.com"
		rec := e.a6(regForm(email, "Plain User", "password", itStrongPassword))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("plain A6 status=%d body=%s", rec.Code, rec.Body.String())
		}
		plain := regCookie(t, rec)
		get := adminDo(e.srv, http.MethodGet, "/admin/v1/users", map[string]string{
			"Cookie": plain.Name + "=" + plain.Value,
		}, "")
		if get.Code != http.StatusForbidden {
			t.Fatalf("status=%d, want 403 body=%s", get.Code, get.Body.String())
		}
		if !strings.Contains(get.Body.String(), `"code":"access_denied"`) {
			t.Errorf("body missing access_denied: %s", get.Body.String())
		}
		// The log carries the PDP's own deny reason — never the wire body.
		if got := logSince(&logs, mark); !strings.Contains(got, `"reason":"no_matching_grant"`) {
			t.Errorf("deny log missing PDP reason no_matching_grant:\n%s", got)
		}
	})

	t.Run("I3 tenant-admin session", func(t *testing.T) {
		get := adminDo(e.srv, http.MethodGet, "/admin/v1/users?limit=200", e.adminHeaders(""), "")
		if get.Code != http.StatusOK {
			t.Fatalf("status=%d, want 200 body=%s", get.Code, get.Body.String())
		}
		want := `"id":"` + e.subjectOf(t, e.adminEmail) + `"`
		if !strings.Contains(get.Body.String(), want) {
			t.Errorf("allow path body missing the admin user %s: %s", want, get.Body.String())
		}
	})

	t.Run("I4 PDP-down branches", func(t *testing.T) {
		hdr := e.adminHeaders("")
		assertDeny := func(t *testing.T, h http.Handler, wantLog string) {
			t.Helper()
			mark := logs.Len()
			get := adminDo(h, http.MethodGet, "/admin/v1/users", hdr, "")
			if get.Code != http.StatusForbidden {
				t.Fatalf("status=%d, want 403 body=%s", get.Code, get.Body.String())
			}
			if ct := get.Header().Get("Content-Type"); ct != "application/problem+json" {
				t.Errorf("handler reached: Content-Type=%q", ct) // handler would answer application/json
			}
			if !strings.Contains(get.Body.String(), `"code":"access_denied"`) {
				t.Errorf("body missing access_denied: %s", get.Body.String())
			}
			if got := logSince(&logs, mark); !strings.Contains(got, wantLog) {
				t.Errorf("deny log missing %q:\n%s", wantLog, got)
			}
		}
		t.Run("a checker nil", func(t *testing.T) {
			cfg := pepCfgCopy(e)
			cfg.Checker = nil
			assertDeny(t, rebuildPEP(t, e, cfg), "pep: deny (checker unavailable)")
		})
		t.Run("b checker faults", func(t *testing.T) {
			cfg := pepCfgCopy(e)
			cfg.Checker = downChecker{}
			assertDeny(t, rebuildPEP(t, e, cfg), `"pdp_failure":true`)
		})
		t.Run("c real checker 1ns", func(t *testing.T) {
			cfg := pepCfgCopy(e)
			cfg.Checker = realChecker(t, e, time.Nanosecond, 30*time.Second)
			// The PDP's own deny-always path: 403, handler never reached.
			mark := logs.Len()
			get := adminDo(rebuildPEP(t, e, cfg), http.MethodGet, "/admin/v1/users", hdr, "")
			if get.Code != http.StatusForbidden {
				t.Fatalf("status=%d, want 403 body=%s", get.Code, get.Body.String())
			}
			if ct := get.Header().Get("Content-Type"); ct != "application/problem+json" {
				t.Errorf("handler reached: Content-Type=%q", ct)
			}
			_ = logSince(&logs, mark) // touch: the deny line must exist
			if got := logSince(&logs, mark); !strings.Contains(got, "pep: deny") {
				t.Errorf("missing deny log:\n%s", got)
			}
		})
	})

	t.Run("I5 cross-tenant session", func(t *testing.T) {
		// A session minted under tenant B (a plain env; B never drives the
		// admin API) presented to tenant A's router: the session row is
		// invisible under tenant A's ctx (rule 4) ⇒ no principal ⇒ 401.
		b := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
		email := "pep-b-" + uuid.NewString()[:8] + "@example.com"
		rec := b.a6(regForm(email, "Tenant B", "password", itStrongPassword))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("tenant B A6 status=%d body=%s", rec.Code, rec.Body.String())
		}
		cookie := regCookie(t, rec)
		get := adminDo(e.srv, http.MethodGet, "/admin/v1/users", map[string]string{
			"Cookie": cookie.Name + "=" + cookie.Value,
		}, "")
		if get.Code != http.StatusUnauthorized {
			t.Fatalf("status=%d, want 401 (cross-tenant session must resolve to nothing) body=%s",
				get.Code, get.Body.String())
		}
	})

	t.Run("I6 exempt without a principal", func(t *testing.T) {
		if hz := adminDo(e.srv, http.MethodGet, "/healthz", nil, ""); hz.Code != http.StatusOK {
			t.Errorf("/healthz status=%d, want 200", hz.Code)
		}
		asset := adminDo(e.srv, http.MethodGet, "/assets/does-not-exist.css", nil, "")
		if asset.Code == http.StatusUnauthorized || asset.Code == http.StatusForbidden {
			t.Errorf("asset path denied: status=%d body=%s", asset.Code, asset.Body.String())
		}
	})

	t.Run("I7 unclassified route", func(t *testing.T) {
		get := adminDo(e.srv, http.MethodGet, "/it/unclassified", e.adminHeaders(""), "")
		if get.Code != http.StatusForbidden || !strings.Contains(get.Body.String(), `"code":"unclassified_route"`) {
			t.Fatalf("status=%d body=%s, want 403 unclassified_route", get.Code, get.Body.String())
		}
	})

	t.Run("I8 both-fields route", func(t *testing.T) {
		get := adminDo(e.srv, http.MethodGet, "/it/both", e.adminHeaders(""), "")
		if get.Code != http.StatusForbidden || !strings.Contains(get.Body.String(), `"code":"ambiguous_route"`) {
			t.Fatalf("status=%d body=%s, want 403 ambiguous_route", get.Code, get.Body.String())
		}
	})

	t.Run("I9 bootstrap idempotent + CLI", func(t *testing.T) {
		ctx := context.Background()
		policyVersion := func() int64 {
			t.Helper()
			var v int64
			if err := e.owner.QueryRow(ctx,
				`SELECT version FROM authz.policy_state WHERE tenant_id = $1`, e.tenantID).
				Scan(&v); err != nil {
				t.Fatalf("read policy_version: %v", err)
			}
			return v
		}
		// Seed set v1; the setup grant (§4 step 6) is the ONE bump.
		if v := policyVersion(); v != 2 {
			t.Fatalf("policy_version=%d after setup, want 2 (seed 1 + one grant)", v)
		}
		cfg9 := authz.AdminConfig{TenantID: e.tenantID, Region: e.region}
		deps9 := authz.AdminDeps{
			TenantPool: e.tenantPool, Audit: audit.NewStore(e.owner),
			Log: testLog(), Principals: directory.NewPrincipalReader(e.tenantPool),
		}
		subject := e.subjectOf(t, e.adminEmail)

		// Second run of the store path: nil, no bump.
		if err := authz.EnsureUserAssignment(ctx, cfg9, deps9, "tenant-admin", subject); err != nil {
			t.Fatalf("second EnsureUserAssignment: %v", err)
		}
		// CLI -email path — the demo's out-of-band bootstrap (§3.9): resolves
		// the identifier and writes through the same store path.
		if err := runAuthzGrant([]string{
			"-tenant", e.tenantID, "-email", e.adminEmail, "-region", e.region,
		}); err != nil {
			t.Fatalf("authz-grant -email: %v", err)
		}
		if v := policyVersion(); v != 2 {
			t.Fatalf("policy_version=%d after two more grants, want 2 (idempotent)", v)
		}
		// Exactly one assignment audit row (the setup grant) — metadata-only:
		// role/subject ids, never the identifier.
		const auditQ = `SELECT count(*) FROM audit.audit_log WHERE tenant_id = $1 AND action = 'authz.assignment.added'`
		if n := e.countAudit(t, auditQ, e.tenantID); n != 1 {
			t.Fatalf("assignment audit rows=%d, want 1", n)
		}
		var payload string
		if err := e.owner.QueryRow(ctx,
			`SELECT payload::text FROM audit.audit_log WHERE tenant_id = $1 AND action = 'authz.assignment.added'`,
			e.tenantID).Scan(&payload); err != nil {
			t.Fatalf("read assignment payload: %v", err)
		}
		if strings.Contains(payload, "@") {
			t.Errorf("assignment audit payload carries PII: %s", payload)
		}
		// The granted session's request (I3's setup, asserted standalone).
		if get := adminDo(e.srv, http.MethodGet, "/admin/v1/users?limit=200", e.adminHeaders(""), ""); get.Code != http.StatusOK {
			t.Errorf("granted session status=%d, want 200 body=%s", get.Code, get.Body.String())
		}
	})

	t.Run("I10 idempotency under PEP", func(t *testing.T) {
		ctx := context.Background()
		const countQ = `SELECT count(*) FROM directory.idempotency_keys WHERE tenant_id = $1 AND surface = 'POST /admin/v1/users'`
		count := func() int {
			t.Helper()
			var n int
			if err := e.owner.QueryRow(ctx, countQ, e.tenantID).Scan(&n); err != nil {
				t.Fatalf("count idempotency rows: %v", err)
			}
			return n
		}
		key := uuid.NewString()
		body := `{"email":"pep-idem-` + uuid.NewString()[:8] + `@example.com","name":"Idem User"}`

		// Denied (no session) FIRST: the deny must claim nothing — the same
		// key stays free for the granted request below.
		denied := adminDo(e.srv, http.MethodPost, "/admin/v1/users", map[string]string{
			"Content-Type": "application/json", "Idempotency-Key": key,
		}, body)
		if denied.Code != http.StatusUnauthorized {
			t.Fatalf("denied POST status=%d, want 401 body=%s", denied.Code, denied.Body.String())
		}
		if n := count(); n != 0 {
			t.Fatalf("denied POST claimed %d idempotency rows, want 0", n)
		}

		first := adminDo(e.srv, http.MethodPost, "/admin/v1/users", e.adminHeaders(key), body)
		if first.Code != http.StatusCreated {
			t.Fatalf("granted POST status=%d, want 201 body=%s", first.Code, first.Body.String())
		}
		second := adminDo(e.srv, http.MethodPost, "/admin/v1/users", e.adminHeaders(key), body)
		if second.Code != first.Code || second.Body.String() != first.Body.String() {
			t.Fatalf("replay not byte-identical: first=(%d,%q) second=(%d,%q)",
				first.Code, first.Body.String(), second.Code, second.Body.String())
		}
		if n := count(); n != 1 {
			t.Fatalf("idempotency rows=%d after granted replay, want 1", n)
		}
	})
}

// ---- I11: the coverage walk (§3.8 assertions 1–5) ----

func TestPEPCoverageWalk(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false, admin: true, pep: true})

	// Assertion 1 — chi's registered set ⇄ (gated 31-row table ∪ exact exempt
	// set). This env carries no fixture extras, so e.srv IS the production
	// router main builds.
	cr, ok := e.srv.(chi.Router)
	if !ok {
		t.Fatalf("NewRouter returned %T, want chi.Router", e.srv)
	}
	got := map[string]bool{}
	for _, r := range cr.Routes() {
		// chi v5.3.2: one Route per pattern; the methods are the Handlers keys.
		for method := range r.Handlers {
			got[method+" "+r.Pattern] = true
		}
	}
	want := map[string]bool{}
	for k := range pepGated {
		want[k] = true
	}
	for _, k := range pepExempt {
		want[k] = true
	}
	for k := range want {
		if !got[k] {
			t.Errorf("route %s registered in neither router nor exempt set", k)
		}
	}
	for k := range got {
		if !want[k] {
			t.Errorf("router registers %s outside the classified∪exempt contract", k)
		}
	}
	if len(got) != len(want) {
		t.Errorf("router routes=%d, contract=%d", len(got), len(want))
	}

	// Assertion 2 — every gated row's Permission equals the §3.4 table (a
	// swapped permission fails even when still in the vocabulary).
	gatedFromRoutes := map[string]string{}
	for _, rt := range e.routes {
		if rt.Permission != "" {
			gatedFromRoutes[rt.Method+" "+rt.Path] = rt.Permission
		}
	}
	if len(gatedFromRoutes) != len(pepGated) {
		t.Errorf("classified routes=%d, table=%d", len(gatedFromRoutes), len(pepGated))
	}
	for k, perm := range pepGated {
		gotPerm, ok := gatedFromRoutes[k]
		if !ok {
			t.Errorf("table route %s not classified on the router", k)
			continue
		}
		if gotPerm != perm {
			t.Errorf("route %s permission=%q, want %q", k, gotPerm, perm)
		}
	}

	// Assertion 3 — every table permission ∈ authz.BuiltinPermissions (the
	// seed vocabulary the PDP knows).
	known := map[string]bool{}
	for _, spec := range authz.BuiltinPermissions {
		known[spec.Name] = true
	}
	for _, perm := range pepGated {
		if !known[perm] {
			t.Errorf("permission %q not in authz.BuiltinPermissions", perm)
		}
	}

	// Assertion 4 — dynamic walk: every gated row, no cookie, dummy path
	// params ⇒ 401. A missing PEP would answer 200/400/404 instead.
	paramRe := regexp.MustCompile(`\{[^}]+\}`)
	keys := make([]string, 0, len(pepGated))
	for k := range pepGated {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts := strings.SplitN(k, " ", 2)
		method, path := parts[0], paramRe.ReplaceAllString(parts[1], "x")
		rec := adminDo(e.srv, method, path, nil, "")
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("walk %s %s = %d, want 401 (PEP missing or exempt?)", method, path, rec.Code)
		}
	}

	// Assertion 5 — the exempt health row serves without a principal.
	if hz := adminDo(e.srv, http.MethodGet, "/healthz", nil, ""); hz.Code != http.StatusOK {
		t.Errorf("/healthz status=%d, want 200", hz.Code)
	}
}

// ---- I12: PDP-down through the HTTP stack with the real store (Q3) ----

func TestPEPPDPTimeoutHTTP(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false, admin: true, pep: true})

	cfg := pepCfgCopy(e)
	// The exact wireAuthzChecker construction minus the registry, with the
	// design's 1ns budget (CacheTTL: 0): every Check times out ⇒ deny-always.
	cfg.Checker = realChecker(t, e, time.Nanosecond, 0)
	router := rebuildPEP(t, e, cfg)

	body := `{"email":"pep-timeout-` + uuid.NewString()[:8] + `@example.com","name":"Timeout User"}`
	rec := adminDo(router, http.MethodPost, "/admin/v1/users", e.adminHeaders(uuid.NewString()), body)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status=%d, want 403 (timeout must deny) body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"code":"access_denied"`) {
		t.Errorf("body missing access_denied: %s", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("handler reached: Content-Type=%q", ct)
	}
}
