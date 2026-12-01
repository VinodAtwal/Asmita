//go:build integration

// 034b §4 I1–I3 — the PII boundary as canary tests over the three stores a
// login touches: the slog sink, audit.audit_log and authn.outbox. §3.4's
// K1–K6 are one t.Run scenario each: the canary is the actual secret in play
// (typed password, manual key, backup code, recovery code, minted tokens),
// and after the flow it must appear in NONE of the three stores. K7 rides K1
// and K2 (distinct X-Request-IDs landing on the two login rows, op_id
// non-empty); K8 rides the same two scenarios (audit_log.id == outbox.event_id
// for both facts, SH-D2). A separate negative control proves the detector can
// fail, so the zeroes are a boundary and not a blind spot.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The K1/K2 passwords and K7's two correlation ids (§3.4). ids.Valid admits
// both ids: 1..128 printable ASCII.
const (
	canaryPw       = "Canary-Pw!2026-9f3b7e2a"
	canaryCorrFail = "canary-corr-034b-fail"
	canaryCorrOK   = "canary-corr-034b-ok"
)

// auditCanaryCount counts audit rows whose envelope could carry the canary
// (payload, corr_id, op_id) for the env's tenant. strpos, not LIKE: canaries
// and token values contain `_`, which LIKE treats as a single-char wildcard.
func (e *oidcEnv) auditCanaryCount(t *testing.T, canary string) int {
	t.Helper()
	var n int
	if err := e.owner.QueryRow(context.Background(),
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1
		    AND (strpos(payload::text, $2) > 0
		      OR strpos(corr_id, $2) > 0
		      OR strpos(op_id, $2) > 0)`,
		e.tenantID, canary).Scan(&n); err != nil {
		t.Fatalf("audit canary count: %v", err)
	}
	return n
}

// outboxCanaryCount counts authn.outbox rows carrying the canary payload.
func (e *oidcEnv) outboxCanaryCount(t *testing.T, canary string) int {
	t.Helper()
	var n int
	if err := e.sys.QueryRow(context.Background(),
		`SELECT count(*) FROM authn.outbox
		  WHERE tenant_id = $1 AND strpos(payload::text, $2) > 0`,
		e.tenantID, canary).Scan(&n); err != nil {
		t.Fatalf("outbox canary count: %v", err)
	}
	return n
}

// assertNoCanary is the §3.4 assertion: the canary reaches no store.
func (e *oidcEnv) assertNoCanary(t *testing.T, logs *bytes.Buffer, canary, what string) {
	t.Helper()
	require.NotContains(t, logs.String(), canary, "%s leaked into the log sink", what)
	require.Zero(t, e.auditCanaryCount(t, canary), "%s leaked into audit.audit_log", what)
	require.Zero(t, e.outboxCanaryCount(t, canary), "%s leaked into authn.outbox", what)
}

// loginFactPair counts audit twins for one login fact: audit_log.id ==
// outbox.event_id (SH-D2 / K8). The join runs on the owner pool — the
// login-role pools hold no grant on the audit schema.
func (e *oidcEnv) loginFactPair(t *testing.T, subject string) int {
	t.Helper()
	var n int
	if err := e.owner.QueryRow(context.Background(),
		`SELECT count(*) FROM authn.outbox o
		  JOIN audit.audit_log a ON a.id = o.event_id
		 WHERE o.tenant_id = $1 AND o.subject = $2`,
		e.tenantID, subject).Scan(&n); err != nil {
		t.Fatalf("pair count: %v", err)
	}
	return n
}

// mapKeys returns a payload map's keys for the exact-set I3 assertions.
func mapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// TestPIICanary runs §3.4's K1–K6 as one scenario each: every canary is the
// real secret in the flow, and none may reach the log sink, audit.audit_log
// or authn.outbox.
func TestPIICanary(t *testing.T) {
	t.Run("K1 failed login", canaryK1)
	t.Run("K2 K3 login and tokens", canaryK2K3)
	t.Run("K4 totp manual key", canaryK4)
	t.Run("K5 backup code issue and consume", canaryK5)
	t.Run("K6 recovery code", canaryK6)
}

// canaryK1 — §3.4 K1 (failed login, F1 path) + K7's failure half + I4's
// wrong-password row + I3's failure pairing and metadata-only payload.
func canaryK1(t *testing.T) {
	var logs bytes.Buffer
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false, logOut: &logs})
	loginURL := startFlow(t, e, nil)
	reqID := loginURL.Query().Get("authRequestID")
	target := loginURL.RequestURI()

	hdrs := e.browser()
	hdrs["X-Request-ID"] = canaryCorrFail
	rec := e.do(http.MethodPost, target, hdrs, url.Values{
		"authRequestID": {reqID}, "action": {"continue"}, "identifier": {e.loginIdentifier},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "A1→A2: %s", rec.Body.String())
	target = pathOf(t, rec.Header().Get("Location"))

	rec = e.do(http.MethodPost, target, hdrs, url.Values{
		"authRequestID": {reqID}, "action": {"verify"}, "password": {canaryPw},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "a wrong password must fail closed: %s", rec.Body.String())
	require.Equal(t, http.StatusOK, e.do(http.MethodGet, target, nil, nil).Code)

	// §3.4 K1: the typed password reaches none of the three stores.
	e.assertNoCanary(t, &logs, canaryPw, "K1 typed password")

	// I4 (F1, wrong password): one attempt patched + last_error on the row.
	var attempts int
	var lastError string
	if err := e.sys.QueryRow(context.Background(),
		`SELECT attempts, last_error_code FROM authn.auth_requests
		  WHERE tenant_id = $1 AND id = $2`,
		e.tenantID, reqID).Scan(&attempts, &lastError); err != nil {
		t.Fatalf("read sign-in row: %v", err)
	}
	require.Equal(t, 1, attempts, "one wrong password = one attempt")
	require.Equal(t, "invalid_credentials", lastError)

	// K7 (failure half): the failing request's correlation id lands on the
	// row and op_id is minted from context (never "").
	var corr, op string
	if err := e.owner.QueryRow(context.Background(),
		`SELECT corr_id, op_id FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.login.failed'`,
		e.tenantID).Scan(&corr, &op); err != nil {
		t.Fatalf("failed audit envelope: %v", err)
	}
	require.Equal(t, canaryCorrFail, corr, "the failed row must carry its request's correlation id")
	require.NotEmpty(t, op, "op_id must be minted from context, never empty")

	// K8 (failure half): exactly one fact with exactly one audit twin.
	require.Equal(t, 1, e.loginFactPair(t, "authn.v1.login.failed"),
		"the failed fact must share its event_id with one audit row")

	// I3 metadata-only: exactly the §3.2 keys — reason, the attempt count and
	// the identifier FINGERPRINT (never the identifier itself).
	var payload []byte
	if err := e.sys.QueryRow(context.Background(),
		`SELECT payload FROM authn.outbox
		  WHERE tenant_id = $1 AND subject = 'authn.v1.login.failed'`,
		e.tenantID).Scan(&payload); err != nil {
		t.Fatalf("failed fact payload: %v", err)
	}
	var got map[string]any
	require.NoError(t, json.Unmarshal(payload, &got))
	require.ElementsMatch(t, []string{"reason", "attempts", "identifier_fp"}, mapKeys(got),
		"the failed fact payload must be metadata-only, got %v", got)
}

// canaryK2K3 — §3.4 K2 (successful login whose REAL password is the canary)
// and K3 (the minted access/refresh/id token values) + K7's success half +
// I3's succeeded pairing and metadata-only payload.
func canaryK2K3(t *testing.T) {
	var logs bytes.Buffer
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false, admin: true, logOut: &logs})
	email := "k2-" + uuid.NewString()[:8] + "@example.test"
	e.registerAccount(t, email, "K Two", "password", canaryPw)

	// The scope override adds offline_access so K3 has a refresh token.
	loginURL := startFlow(t, e, url.Values{"scope": {"openid profile email offline_access"}})
	reqID := loginURL.Query().Get("authRequestID")
	target := loginURL.RequestURI()
	rec := e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"continue"}, "identifier": {email},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "A1→A2: %s", rec.Body.String())
	target = pathOf(t, rec.Header().Get("Location"))
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"verify"}, "password": {canaryPw},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "the canary password must verify: %s", rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "/consent")

	// Consent is driven here rather than through finishConsent so the ALLOW
	// request — where the success hook runs (consent.go:140) — carries K7's
	// succeeding correlation id.
	hdrs := e.browser()
	hdrs["X-Request-ID"] = canaryCorrOK
	consent := "/t/" + e.slug + "/consent?authRequestID=" + reqID
	rec = e.do(http.MethodGet, consent, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code, "A5 GET: %s", rec.Body.String())
	rec = e.do(http.MethodPost, consent, hdrs, url.Values{
		"authRequestID": {reqID}, "action": {"allow"},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "A5 allow: %s", rec.Body.String())
	target = pathOf(t, rec.Header().Get("Location"))
	rec = e.do(http.MethodGet, target, nil, nil)
	require.Equal(t, http.StatusFound, rec.Code, "finalize: %d %s", rec.Code, rec.Body.String())
	loc, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	code := loc.Query().Get("code")
	require.NotEmpty(t, code, "no code in callback %q", loc)

	disc := e.discover(t)
	// startFlow pinned the challenge to s256("flow-verifier"); the exchange
	// must present that verifier.
	rec = e.exchangeCode(t, disc, webClientID, "flow-verifier", code)
	require.Equal(t, http.StatusOK, rec.Code, "token: %d %s", rec.Code, rec.Body.String())
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		IDToken      string `json:"id_token"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tok))
	require.NotEmpty(t, tok.AccessToken, "K3 needs an access token: %s", rec.Body.String())
	require.NotEmpty(t, tok.RefreshToken, "K3 needs a refresh token (scope=offline_access): %s", rec.Body.String())
	require.NotEmpty(t, tok.IDToken)

	// §3.4 K2/K3: the password and every minted token reach no store.
	e.assertNoCanary(t, &logs, canaryPw, "K2 registered password")
	e.assertNoCanary(t, &logs, tok.AccessToken, "K3 access token")
	e.assertNoCanary(t, &logs, tok.RefreshToken, "K3 refresh token")
	e.assertNoCanary(t, &logs, tok.IDToken, "K3 id token")

	// I5 cross-check + K8 (success half): exactly one funnel row (the
	// registration direct-session writes none), one audit twin.
	require.Equal(t, 1, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.login.succeeded'`,
		e.tenantID), "exactly one authn.login.succeeded per session creation")
	require.Equal(t, 1, e.loginFactPair(t, "authn.v1.login.succeeded"),
		"the succeeded fact must share its event_id with one audit row")

	// K7 (success half): the ALLOW request's correlation id on the row,
	// op_id minted (never "").
	var corr, op string
	if err := e.owner.QueryRow(context.Background(),
		`SELECT corr_id, op_id FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.login.succeeded'`,
		e.tenantID).Scan(&corr, &op); err != nil {
		t.Fatalf("succeeded audit envelope: %v", err)
	}
	require.Equal(t, canaryCorrOK, corr, "the succeeded row must carry the ALLOW request's correlation id")
	require.NotEmpty(t, op, "op_id must be minted from context, never empty")

	// I3 metadata-only: the funnel payload is exactly the §3.1 keys.
	var payload []byte
	if err := e.sys.QueryRow(context.Background(),
		`SELECT payload FROM authn.outbox
		  WHERE tenant_id = $1 AND subject = 'authn.v1.login.succeeded'`,
		e.tenantID).Scan(&payload); err != nil {
		t.Fatalf("succeeded fact payload: %v", err)
	}
	var got map[string]any
	require.NoError(t, json.Unmarshal(payload, &got))
	require.ElementsMatch(t, []string{"client_id", "amr", "aal", "acr"}, mapKeys(got),
		"the succeeded fact payload must be metadata-only, got %v", got)
}

// canaryK4 — §3.4 K4: the TOTP manual key rendered on the A9a page is in play
// in the browser and must reach no store.
func canaryK4(t *testing.T) {
	var logs bytes.Buffer
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false, logOut: &logs})
	setTenantPolicies(t, e, `{"mfa.required":"required"}`)
	en := enrolMFA(t, e)
	require.NotEmpty(t, en.manual, "A9a must render a manual key")
	e.assertNoCanary(t, &logs, en.manual, "K4 TOTP manual key")
}

// canaryK5 — §3.4 K5: a backup-code set is issued (A10 display-once) and one
// code is consumed (A4 backup mode); neither the consumed code nor its
// siblings reach a store.
func canaryK5(t *testing.T) {
	var logs bytes.Buffer
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false, logOut: &logs})
	setTenantPolicies(t, e, `{"mfa.required":"required"}`)
	en := enrolMFA(t, e)
	require.NotEmpty(t, en.codes)

	landing, reqID := driveToNextStep(t, e, startFlow(t, e, nil), nil)
	require.Contains(t, landing, "/mfa", "enrolled subject must land on A4, got %s", landing)
	action := backupForm(t, e, landing, reqID)
	rec := e.do(http.MethodPost, action, e.browser(), url.Values{
		"authRequestID": {reqID}, "mode": {"backup"}, "code": {en.codes[0]},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "backup verify: %d %s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "/consent", "a live code must reach consent")

	e.assertNoCanary(t, &logs, en.codes[0], "K5 consumed backup code")
	for i, c := range en.codes[1:] {
		e.assertNoCanary(t, &logs, c, fmt.Sprintf("K5 issued backup code #%d", i+2))
	}
}

// canaryK6 — §3.4 K6: the recovery code exists in plaintext only in the
// mailbox and the A12 form; authn.recovery_codes stores the keyed HMAC, and
// no store may carry the plaintext.
func canaryK6(t *testing.T) {
	requireMailpit(t)
	var logs bytes.Buffer
	e := newOIDCEnvOpts(t, oidcEnvOpts{
		wireConfig: true, loginStub: false, admin: true,
		notifier: "smtp", smtpAddr: smtpAddr(), logOut: &logs,
	})
	email := "k6-" + uuid.NewString()[:8] + "@example.test"
	e.registerAccount(t, email, "K Six", "password", itStrongPassword)

	require.Equal(t, http.StatusOK, e.a11(email).Code, "A11 must answer uniformly")
	code := mailpitCode(t, email)
	require.NotEmpty(t, code)
	rec := e.a12(code, "K6-New-Pw!2026-xyz")
	require.Equal(t, http.StatusOK, rec.Code, "A12 with the mailed code: %d %s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "Password updated")

	e.assertNoCanary(t, &logs, code, "K6 recovery code")
}

// TestPIICanaryNegativeControl is I1's negative control: the same detector
// over output from the UNGUARDED (pre-034b) handler sees the planted canary,
// while the production guard drops it — so the scenario zeroes are a real
// boundary, not a blind spot.
func TestPIICanaryNegativeControl(t *testing.T) {
	var unguarded bytes.Buffer
	slog.New(slog.NewTextHandler(&unguarded, nil)).Info("planted", "password", canaryPw)
	require.Contains(t, unguarded.String(), canaryPw,
		"the unguarded handler must show what the detector looks for")

	var guarded bytes.Buffer
	newJSONLogger(&guarded).Info("planted", "password", canaryPw)
	require.NotContains(t, guarded.String(), canaryPw,
		"the production guard must redact the same line")
}
