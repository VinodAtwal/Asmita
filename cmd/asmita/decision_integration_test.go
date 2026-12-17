//go:build integration

package main

// M3.5 decision-audit proofs (036e §4): I1–I8 drive the REAL composition —
// session-cookie principal + PG PDP + the classified route table — through a
// router whose PEP config carries the audit store (pepCfgCopy + Auditor), and
// read audit.audit_log back on the owner pool. I9 (migration replay) lives in
// cmd/asmita/internal/migrate/audit_migration_integration_test.go.
//
// Existing-suite guard (036e §4): only THIS test's routers set cfg.Auditor —
// e.srv and every other harness keep nil ⇒ zero decision rows elsewhere, so
// every pre-existing audit count assertion stays green.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/audit"
	authzcontract "github.com/VinodAtwal/Asmita/modules/authz/contract"
)

// decisionRow is one authz.decision.* audit row read back on the owner pool.
// No Source field: `audit_log` has no `source` column (036e §3.3 — Source is
// set on the Entry, outbox-only, never persisted); Entity lands in `subject`.
type decisionRow struct {
	Action  string
	Actor   string
	Entity  string
	Outcome string
	Payload string
}

// decisionRows reads every decision row for one correlation id.
func (e *oidcEnv) decisionRows(t *testing.T, corr string) []decisionRow {
	t.Helper()
	rows, err := e.owner.Query(context.Background(),
		`SELECT action, actor, subject, outcome, payload::text
		   FROM audit.audit_log
		  WHERE tenant_id = $1 AND corr_id = $2 AND action LIKE 'authz.decision.%'
		  ORDER BY occurred_at, id`, e.tenantID, corr)
	if err != nil {
		t.Fatalf("decision rows: %v", err)
	}
	defer rows.Close()
	var out []decisionRow
	for rows.Next() {
		var r decisionRow
		if err := rows.Scan(&r.Action, &r.Actor, &r.Entity, &r.Outcome, &r.Payload); err != nil {
			t.Fatalf("scan decision row: %v", err)
		}
		out = append(out, r)
	}
	return out
}

// decisionPayload unmarshals a decision row's payload for the key/value asserts.
func decisionPayload(t *testing.T, r decisionRow) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(r.Payload), &m); err != nil {
		t.Fatalf("payload %q: %v", r.Payload, err)
	}
	return m
}

// corrDo drives h with an explicit X-Request-ID so a subtest's rows read back
// by corr id (the gateway middleware adopts a valid inbound id).
func corrDo(h http.Handler, method, path string, hdr map[string]string, body, corr string) *httptest.ResponseRecorder {
	h2 := map[string]string{"X-Request-ID": corr}
	for k, v := range hdr {
		h2[k] = v
	}
	return adminDo(h, method, path, h2, body)
}

// decisionEnv builds the shared M3.5 env: the production posture + admin API +
// a PEP config carrying the REAL audit store (the design's I1/I2 guard: only
// these routers write decision rows).
func decisionEnv(t *testing.T) (*oidcEnv, http.Handler) {
	t.Helper()
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false, admin: true, pep: true})
	cfg := pepCfgCopy(e)
	cfg.Auditor = audit.NewStore(e.owner)
	return e, rebuildPEP(t, e, cfg)
}

func TestDecisionAudit(t *testing.T) {
	e, h := decisionEnv(t)
	adminSubject := e.subjectOf(t, e.adminEmail)

	// I1's recorded allow row feeds I6's replay (same enforcement event).
	var allowVersion float64

	t.Run("I1 allow row", func(t *testing.T) {
		corr := "dec-i1-" + uuid.NewString()[:8]
		hdr := e.adminHeaders("")
		rec := corrDo(h, http.MethodGet, "/admin/v1/users?limit=200", hdr, "", corr)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d, want 200 body=%s", rec.Code, rec.Body.String())
		}
		rows := e.decisionRows(t, corr)
		if len(rows) != 1 {
			t.Fatalf("decision rows=%d, want exactly 1", len(rows))
		}
		r := rows[0]
		if r.Action != "authz.decision.allow" || r.Actor != adminSubject ||
			r.Entity != "user.read" {
			t.Errorf("row = %+v, want allow/adminSubject/user.read", r)
		}
		if r.Outcome != "success" {
			t.Errorf("outcome = %q, want success (S1 via the 000005 column)", r.Outcome)
		}
		pl := decisionPayload(t, r)
		keys := mapKeys(pl)
		sort.Strings(keys)
		want := []string{"policy_version", "reason", "resource_id", "resource_type", "session_id"}
		if strings.Join(keys, ",") != strings.Join(want, ",") {
			t.Errorf("payload keys = %v, want %v", keys, want)
		}
		if pl["resource_type"] != "user" || pl["resource_id"] != "user.read" || pl["reason"] != "granted" {
			t.Errorf("payload values wrong: %#v", pl)
		}
		if pl["session_id"] != e.adminCookie.Value {
			t.Errorf("session_id = %v, want the live session id (Q8 = b)", pl["session_id"])
		}
		pv, ok := pl["policy_version"].(float64)
		if !ok || pv < 1 {
			t.Fatalf("policy_version = %v, want >= 1", pl["policy_version"])
		}
		allowVersion = pv
	})

	t.Run("I2 deny row", func(t *testing.T) {
		email := "pep-dec-" + uuid.NewString()[:8] + "@example.com"
		rec := e.a6(regForm(email, "Dec Deny", "password", itStrongPassword))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("A6 status=%d body=%s", rec.Code, rec.Body.String())
		}
		cookie := regCookie(t, rec)
		corr := "dec-i2-" + uuid.NewString()[:8]
		get := corrDo(h, http.MethodGet, "/admin/v1/users", map[string]string{
			"Cookie": cookie.Name + "=" + cookie.Value,
		}, "", corr)
		if get.Code != http.StatusForbidden {
			t.Fatalf("status=%d, want 403 body=%s", get.Code, get.Body.String())
		}
		rows := e.decisionRows(t, corr)
		if len(rows) != 1 {
			t.Fatalf("decision rows=%d, want 1", len(rows))
		}
		r := rows[0]
		if r.Action != "authz.decision.deny" || r.Outcome != "denied" {
			t.Errorf("row = %+v, want deny/denied", r)
		}
		if r.Actor != e.subjectOf(t, email) {
			t.Errorf("actor = %q, want the plain session's subject", r.Actor)
		}
		pl := decisionPayload(t, r)
		if pl["reason"] != "no_matching_grant" {
			t.Errorf("reason = %v, want no_matching_grant", pl["reason"])
		}
		pv, ok := pl["policy_version"].(float64)
		if !ok || pv < 1 {
			t.Errorf("policy_version = %v, want >= 1", pl["policy_version"])
		}
		if pl["session_id"] != cookie.Value {
			t.Errorf("session_id = %v, want the plain session id", pl["session_id"])
		}
	})

	t.Run("I3 pdp timeout deny", func(t *testing.T) {
		cfg := pepCfgCopy(e)
		cfg.Auditor = audit.NewStore(e.owner)
		cfg.Checker = realChecker(t, e, time.Nanosecond, 0)
		h3 := rebuildPEP(t, e, cfg)
		corr := "dec-i3-" + uuid.NewString()[:8]
		get := corrDo(h3, http.MethodGet, "/admin/v1/users", e.adminHeaders(""), "", corr)
		if get.Code != http.StatusForbidden {
			t.Fatalf("status=%d, want 403 (timeout denies) body=%s", get.Code, get.Body.String())
		}
		rows := e.decisionRows(t, corr)
		if len(rows) != 1 {
			t.Fatalf("decision rows=%d, want 1", len(rows))
		}
		if rows[0].Action != "authz.decision.deny" || rows[0].Outcome != "denied" {
			t.Errorf("row = %+v, want deny/denied", rows[0])
		}
		pl := decisionPayload(t, rows[0])
		if pl["reason"] != "pdp_timeout" {
			t.Errorf("reason = %v, want pdp_timeout (036b static reason)", pl["reason"])
		}
	})

	t.Run("I4 unauthenticated writes nothing", func(t *testing.T) {
		corr := "dec-i4-" + uuid.NewString()[:8]
		get := corrDo(h, http.MethodGet, "/admin/v1/users", nil, "", corr)
		if get.Code != http.StatusUnauthorized {
			t.Fatalf("status=%d, want 401 body=%s", get.Code, get.Body.String())
		}
		if n := len(e.decisionRows(t, corr)); n != 0 {
			t.Fatalf("decision rows=%d, want 0 (Q2(a): no principal to attribute)", n)
		}
	})

	t.Run("I6 replay R2", func(t *testing.T) {
		if allowVersion == 0 {
			t.Fatal("I1 recorded no policy_version")
		}
		ctx := tenancy.WithTenant(context.Background(), tenancy.Tenant{ID: e.tenantID, Region: e.region})
		principal := authzcontract.Principal{Type: "user", ID: adminSubject}
		resource := authzcontract.Resource{Type: "user"}

		// Re-run Check with the recorded row's principal/permission/resource:
		// same verdict and the SAME policy version the row recorded.
		chk1 := realChecker(t, e, 200*time.Millisecond, 0)
		d1, err := chk1.Check(ctx, principal, "user.read", resource)
		if err != nil {
			t.Fatalf("replay Check: %v", err)
		}
		if !d1.Allow {
			t.Fatalf("replay verdict = deny, want the recorded allow")
		}
		if float64(d1.PolicyVersion) != allowVersion {
			t.Errorf("replay policy_version = %d, want the recorded %v", d1.PolicyVersion, allowVersion)
		}

		// A role/permission change bumps policy_state; a fresh-cache recompute
		// yields a NEWER version ⇒ replay detects drift instead of comparing
		// at the wrong version.
		if _, err := e.owner.Exec(ctx,
			`UPDATE authz.policy_state SET version = version + 1, bumped_at = now(), reason = 'replay-drift'
			  WHERE tenant_id = $1`, e.tenantID); err != nil {
			t.Fatalf("bump policy_state: %v", err)
		}
		chk2 := realChecker(t, e, 200*time.Millisecond, 0)
		d2, err := chk2.Check(ctx, principal, "user.read", resource)
		if err != nil {
			t.Fatalf("post-bump Check: %v", err)
		}
		if d2.PolicyVersion <= d1.PolicyVersion {
			t.Errorf("post-bump policy_version = %d, want > %d (drift must be visible)",
				d2.PolicyVersion, d1.PolicyVersion)
		}
	})

	t.Run("I7 real actor", func(t *testing.T) {
		// (a) An admin-API mutation through the PEP: the directory site's
		// recordMutation reads the seeded principal, never "admin".
		corr := "dec-i7-" + uuid.NewString()[:8]
		hdr := e.adminHeaders(uuid.NewString())
		body := `{"name":"dec-actor-` + uuid.NewString()[:8] + `"}`
		rec := corrDo(h, http.MethodPost, "/admin/v1/groups", hdr, body, corr)
		if rec.Code != http.StatusCreated {
			t.Fatalf("group create status=%d, want 201 body=%s", rec.Code, rec.Body.String())
		}
		var actor string
		if err := e.owner.QueryRow(context.Background(),
			`SELECT actor FROM audit.audit_log
			  WHERE tenant_id = $1 AND corr_id = $2 AND action = 'group.create'`,
			e.tenantID, corr).Scan(&actor); err != nil {
			t.Fatalf("read group.create audit row: %v", err)
		}
		if actor != adminSubject {
			t.Errorf("group.create actor = %q, want the session subject %q", actor, adminSubject)
		}
		if rows := e.decisionRows(t, corr); len(rows) != 1 || rows[0].Actor != adminSubject {
			t.Errorf("decision rows = %+v, want one allow row by the subject", rows)
		}

		// (b) The out-of-band CLI path keeps the "admin" fallback: a fresh
		// grant for a second subject writes authz.assignment.added with no
		// principal on ctx.
		email := "pep-dec-cli-" + uuid.NewString()[:8] + "@example.com"
		rec2 := e.a6(regForm(email, "Dec CLI", "password", itStrongPassword))
		if rec2.Code != http.StatusSeeOther {
			t.Fatalf("CLI user A6 status=%d body=%s", rec2.Code, rec2.Body.String())
		}
		subject2 := e.subjectOf(t, email)
		if err := runAuthzGrant([]string{
			"-tenant", e.tenantID, "-email", email, "-region", e.region,
		}); err != nil {
			t.Fatalf("authz-grant: %v", err)
		}
		var cliActor string
		if err := e.owner.QueryRow(context.Background(),
			`SELECT actor FROM audit.audit_log
			  WHERE tenant_id = $1 AND action = 'authz.assignment.added'
			    AND strpos(payload::text, $2) > 0`,
			e.tenantID, subject2).Scan(&cliActor); err != nil {
			t.Fatalf("read CLI assignment audit row: %v", err)
		}
		if cliActor != "admin" {
			t.Errorf("CLI assignment actor = %q, want admin", cliActor)
		}
	})

	t.Run("I8 decision payload PII canary", func(t *testing.T) {
		// Plant real canaries (email + name + a phone-shaped string inside the
		// name) through the admin API, then read them back through the PEP:
		// no decision row may carry any of them in payload, actor or reason.
		suffix := uuid.NewString()[:8]
		canaryEmail := "dec-canary-" + suffix + "@example.com"
		canaryName := "DecCanary +15550001234-" + suffix
		create := e.adminHeaders(uuid.NewString())
		body := `{"email":"` + canaryEmail + `","name":"` + canaryName + `"}`
		if rec := corrDo(h, http.MethodPost, "/admin/v1/users", create, body,
			"dec-i8-create-"+suffix); rec.Code != http.StatusCreated {
			t.Fatalf("plant canary status=%d, want 201 body=%s", rec.Code, rec.Body.String())
		}
		// Control: the canary really is in the directory now.
		var n int
		if err := e.owner.QueryRow(context.Background(),
			`SELECT count(*) FROM directory.users WHERE tenant_id = $1 AND email = $2`,
			e.tenantID, canaryEmail).Scan(&n); err != nil || n != 1 {
			t.Fatalf("canary not planted (n=%d err=%v)", n, err)
		}
		// A read path that renders the planted rows, plus the create decision.
		if rec := corrDo(h, http.MethodGet, "/admin/v1/users?limit=200", e.adminHeaders(""),
			"", "dec-i8-list-"+suffix); rec.Code != http.StatusOK {
			t.Fatalf("list status=%d body=%s", rec.Code, rec.Body.String())
		}
		for _, canary := range []string{canaryEmail, canaryName, "+15550001234-" + suffix} {
			var m int
			if err := e.owner.QueryRow(context.Background(),
				`SELECT count(*) FROM audit.audit_log
				  WHERE tenant_id = $1 AND action LIKE 'authz.decision.%'
				    AND (strpos(payload::text, $2) > 0 OR strpos(actor, $2) > 0)`,
				e.tenantID, canary).Scan(&m); err != nil {
				t.Fatalf("canary query: %v", err)
			}
			if m != 0 {
				t.Errorf("canary %q leaked into %d decision row(s)", canary, m)
			}
		}
	})
}
