//go:build integration

// 032d §6 integration proofs for TOTP MFA + backup codes over the real
// composition (gateway → mount → Flows → mfa.Service → Postgres), driven the
// way a browser drives it: PRG after every POST, Origin on every POST, and the
// auth-request row read back after every redirect.
package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// setTenantPolicies seeds directory.tenant_config for the env's tenant before
// the first request resolves config (confres caches per tenant for 60s and each
// env owns a fresh cache). system_batch holds ALL on the table.
func setTenantPolicies(t *testing.T, e *oidcEnv, policies string) {
	t.Helper()
	if _, err := e.sys.Exec(context.Background(), `
		INSERT INTO directory.tenant_config (tenant_id, region, policies)
		VALUES ($1, $2, $3::jsonb)
		ON CONFLICT (tenant_id) DO UPDATE SET policies = EXCLUDED.policies`,
		e.tenantID, e.region, policies); err != nil {
		t.Fatalf("seed tenant_config: %v", err)
	}
	t.Cleanup(func() {
		_, _ = e.sys.Exec(context.Background(),
			`DELETE FROM directory.tenant_config WHERE tenant_id = $1`, e.tenantID)
	})
}

// stepOf reads the live auth-request step — the "steps observed via row after
// each redirect" proof (032d I7).
func (e *oidcEnv) stepOf(t *testing.T, reqID string) string {
	t.Helper()
	var step string
	if err := e.sys.QueryRow(context.Background(),
		`SELECT step FROM authn.auth_requests WHERE tenant_id = $1 AND id = $2`,
		e.tenantID, reqID).Scan(&step); err != nil {
		t.Fatalf("read step: %v", err)
	}
	return step
}

// totpCode is the test's authenticator app: the 6-digit SHA-1/30s code for the
// grouped base32 manual key. skew shifts the counter — 0 is the live code, a
// skew far outside the server's ±1 window is deterministically wrong (never a
// 1e-6 flake).
func totpCode(t *testing.T, manual string, skew int64) string {
	t.Helper()
	secret := strings.ToUpper(strings.ReplaceAll(manual, " ", ""))
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		t.Fatalf("decode base32 secret %q: %v", secret, err)
	}
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(time.Now().Unix()/30+skew))
	mac := hmac.New(sha1.New, key)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	code := (binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff) % 1_000_000
	return fmt.Sprintf("%06d", code)
}

// driveToNextStep drives A1 → A2 (identifier + password) the way a browser
// does and returns the location the verify redirect landed on. onStep, when
// non-nil, observes the row's step after each redirect.
func driveToNextStep(t *testing.T, e *oidcEnv, loginURL *url.URL, onStep func(step string)) (landing, reqID string) {
	t.Helper()
	reqID = loginURL.Query().Get("authRequestID")
	require.NotEmpty(t, reqID, "no authRequestID in %q", loginURL)
	target := loginURL.RequestURI()
	obs := func() {
		if onStep != nil {
			onStep(e.stepOf(t, reqID))
		}
	}

	// A1.
	rec := e.do(http.MethodGet, target, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code, "A1 status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `name="identifier"`)

	// A1 → A2 (PRG).
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"continue"}, "identifier": {e.loginIdentifier},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "continue status=%d body=%s", rec.Code, rec.Body.String())
	target = pathOf(t, rec.Header().Get("Location"))
	obs()

	// A2.
	rec = e.do(http.MethodGet, target, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code, "A2 status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `type="password"`)

	// A2 → the interposition / challenge / consent landing.
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"verify"}, "password": {e.loginPassword},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "verify status=%d body=%s", rec.Code, rec.Body.String())
	landing = pathOf(t, rec.Header().Get("Location"))
	obs()
	return landing, reqID
}

// mfaEnrol is what enrolMFA observed: the live auth request, the grouped manual
// key the QR shows, the display-once backup codes, and the row's step after
// every redirect.
type mfaEnrol struct {
	reqID  string
	manual string
	codes  []string
	steps  []string
}

var (
	manualKeyRe  = regexp.MustCompile(`data-a-copy-text="([^"]+)"`)
	codesRe      = regexp.MustCompile(`data-a-copy-text="(\d{4}-\d{4}(?:\n\d{4}-\d{4})+)"`)
	formActionRe = regexp.MustCompile(`<form[^>]*action="([^"]+)"`)
)

// backupForm drives A4's backup view the way a browser does: it GETs the
// BackupLink target, asserts the rendered form (label, view toggle and both
// hidden inputs 032d §5.12 mandates), and returns the action URL the form
// posts to — every later POST is exactly what the page sends (hidden
// authRequestID + mode in the body, mode also in the action's query).
func backupForm(t *testing.T, e *oidcEnv, landing, reqID string) string {
	t.Helper()
	rec := e.do(http.MethodGet, landing+"&mode=backup", nil, nil)
	require.Equal(t, http.StatusOK, rec.Code, "backup view status=%d body=%s", rec.Code, rec.Body.String())
	body := rec.Body.String()
	require.Contains(t, body, "Backup code", "backup label missing: %s", body)
	require.Contains(t, body, `name="mode" value="backup"`, "hidden mode input missing: %s", body)
	require.Contains(t, body, `name="authRequestID" value="`+reqID+`"`, "hidden authRequestID missing: %s", body)
	require.Contains(t, body, "Use an authenticator app code", "view toggle missing: %s", body)
	// dddd-dddd (032d D6): the input must admit 9 chars incl. the hyphen.
	require.Contains(t, body, `maxlength="9"`, "backup input length missing: %s", body)
	require.Contains(t, body, `pattern="[0-9-]*"`, "backup input pattern missing: %s", body)
	m := formActionRe.FindStringSubmatch(body)
	require.NotNil(t, m, "form action not found: %s", body)
	action := strings.ReplaceAll(m[1], "&amp;", "&")
	require.Contains(t, action, "mode=backup", "the backup form must post to the backup view, got %s", action)
	return action
}

// enrolMFA drives A1 → A2 → A9a → A9b → A10 exactly as a browser would and
// stops at consent (the caller drives allow/callback). A wrong A9b code is
// posted first — the PRG rejection stays on the enrolment step — then the live
// code; A10 generates the codes and completes on ack=on (server-side
// authority). steps records the row after every redirect (I7).
func enrolMFA(t *testing.T, e *oidcEnv) *mfaEnrol {
	t.Helper()
	out := &mfaEnrol{}
	landing, reqID := driveToNextStep(t, e, startFlow(t, e, nil), func(step string) {
		out.steps = append(out.steps, step)
	})
	out.reqID = reqID
	require.Contains(t, landing, "/register/mfa",
		"unenrolled subject must be interposed onto /register/mfa, got %s", landing)
	require.Equal(t, "enrol_totp", e.stepOf(t, reqID))

	// A9a — the QR + manual key.
	rec := e.do(http.MethodGet, landing, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code, "A9a status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `data:image/png;base64,`)
	m := manualKeyRe.FindStringSubmatch(rec.Body.String())
	require.NotNil(t, m, "manual key not found in A9a: %s", rec.Body.String())
	out.manual = m[1]

	// A9b — the verify sub-view; its form must post to /register/mfa (the
	// step's own route), never /mfa (a hardcoded action would loop through
	// mfaPrologue's step mismatch).
	verifyURL := landing + "&verify=1"
	rec = e.do(http.MethodGet, verifyURL, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code, "A9b status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(),
		`action="/t/`+e.slug+`/register/mfa?authRequestID=`+reqID+`&amp;verify=1"`)

	// A wrong code: PRG back to verify=1, attempts written, step unchanged.
	rec = e.do(http.MethodPost, verifyURL, e.browser(), url.Values{
		"authRequestID": {reqID}, "code": {totpCode(t, out.manual, 1000)},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "wrong code status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "verify=1")
	out.steps = append(out.steps, e.stepOf(t, reqID))
	require.Equal(t, "enrol_totp", out.steps[len(out.steps)-1])
	require.Equal(t, 1, e.countAuthn(t,
		`SELECT attempts FROM authn.auth_requests WHERE tenant_id=$1 AND id=$2`, e.tenantID, reqID))

	// The live code confirms the enrolment → backup codes.
	rec = e.do(http.MethodPost, verifyURL, e.browser(), url.Values{
		"authRequestID": {reqID}, "code": {totpCode(t, out.manual, 0)},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "confirm status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "/register/backup-codes")
	landing = pathOf(t, rec.Header().Get("Location"))
	out.steps = append(out.steps, e.stepOf(t, reqID))
	require.Equal(t, "enrol_codes", out.steps[len(out.steps)-1])

	// A10 empty state → Generate (POST → 200 with the plaintext once).
	rec = e.do(http.MethodGet, landing, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code, "A10 status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "Generate codes")
	rec = e.do(http.MethodPost, landing, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"generate"},
	})
	require.Equal(t, http.StatusOK, rec.Code, "generate status=%d body=%s", rec.Code, rec.Body.String())
	g := codesRe.FindStringSubmatch(rec.Body.String())
	require.NotNil(t, g, "code grid not found: %s", rec.Body.String())
	out.codes = strings.Split(g[1], "\n")
	require.NotEmpty(t, out.codes)

	// Ack → consent (server-side authority: ack=on gates completion).
	rec = e.do(http.MethodPost, landing, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"done"}, "ack": {"on"},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "done status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "/consent")
	out.steps = append(out.steps, e.stepOf(t, reqID))
	require.Equal(t, "consent", out.steps[len(out.steps)-1])
	return out
}

// finishConsent drives A5: GET the consent page, allow, follow the engine's
// finalize, and return the authorization code the client redirect carries.
func finishConsent(t *testing.T, e *oidcEnv, reqID string) string {
	t.Helper()
	target := "/t/" + e.slug + "/consent?authRequestID=" + reqID
	rec := e.do(http.MethodGet, target, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code, "consent GET status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "Allow")
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"allow"},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "allow status=%d body=%s", rec.Code, rec.Body.String())
	target = pathOf(t, rec.Header().Get("Location"))
	rec = e.do(http.MethodGet, target, nil, nil)
	require.Equal(t, http.StatusFound, rec.Code, "finalize status=%d body=%s", rec.Code, rec.Body.String())
	loc, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	code := loc.Query().Get("code")
	require.NotEmpty(t, code, "no code in callback %q", loc)
	return code
}

// I7 (032d §6): interposition — a subject with no enrolment is stopped at A9a,
// confirms with a live TOTP code, generates the backup grid, and completes on
// ack; the row's step is observed after every redirect and allow → the client
// callback carries the code.
func TestMFAInterpositionEnrolment(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	setTenantPolicies(t, e, `{"mfa.required":"required"}`)

	en := enrolMFA(t, e)
	require.Equal(t, []string{"credential", "enrol_totp", "enrol_totp", "enrol_codes", "consent"}, en.steps)
	require.Len(t, en.codes, 10)

	require.NotEmpty(t, finishConsent(t, e, en.reqID))
}

// I6 (032d §6): the full round-trip under mfa.required=required — enrolment,
// then a second login that lands on A4, verifies a live code, and finishes
// with amr=[pwd otp] / aal=2 on the row and acr=urn:asmita:aal2 on the
// issued id_token. I11's three audit actions are asserted at the end: the
// enrolment writes enrolled + backup_codes_issued, the A4 verify writes
// verified — all metadata-only.
func TestMFARoundTripChallenge(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	setTenantPolicies(t, e, `{"mfa.required":"required"}`)
	en := enrolMFA(t, e)

	// Round 2 — the enrolled subject now lands on the A4 challenge.
	landing, reqID := driveToNextStep(t, e, startFlow(t, e, nil), nil)
	require.Contains(t, landing, "/mfa", "enrolled subject must land on A4, got %s", landing)
	require.Equal(t, "mfa", e.stepOf(t, reqID))

	rec := e.do(http.MethodGet, landing, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code, "A4 status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `autocomplete="one-time-code"`)

	// 034b §4 I4 (F2): a rejected challenge code writes the attempt patch +
	// authn.login.failed (reason invalid_code) + its paired fact in ONE tx.
	rec = e.do(http.MethodPost, landing, e.browser(), url.Values{
		"authRequestID": {reqID}, "code": {totpCode(t, en.manual, 1000)},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "wrong code must PRG back: %d %s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "/mfa", "a rejected code must return to A4")
	require.Equal(t, "mfa", e.stepOf(t, reqID), "a rejected code must not advance the step")
	require.Equal(t, 1, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.login.failed'
		    AND payload->>'reason' = 'invalid_code'`,
		e.tenantID), "the rejected code must write its failed row")
	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM authn.outbox
		  WHERE tenant_id = $1 AND subject = 'authn.v1.login.failed'
		    AND payload->>'reason' = 'invalid_code'`,
		e.tenantID), "the rejected code's fact must be paired in the outbox")

	// A live code verifies → consent, with the proof on the row.
	rec = e.do(http.MethodPost, landing, e.browser(), url.Values{
		"authRequestID": {reqID}, "code": {totpCode(t, en.manual, 0)},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "A4 verify status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "/consent")
	require.Equal(t, "consent", e.stepOf(t, reqID))
	var amr []string
	var aal int
	if err := e.sys.QueryRow(context.Background(),
		`SELECT amr, aal FROM authn.auth_requests WHERE tenant_id=$1 AND id=$2`,
		e.tenantID, reqID).Scan(&amr, &aal); err != nil {
		t.Fatalf("read amr/aal: %v", err)
	}
	require.Equal(t, []string{"pwd", "otp"}, amr)
	require.Equal(t, 2, aal)

	// consent → allow → callback → token → the id_token's honest claims.
	code := finishConsent(t, e, reqID)
	disc := e.discover(t)
	rec = e.do(http.MethodPost, pathOf(t, disc.TokenEndpoint), e.basic(webClientID), url.Values{
		"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {authnRedirect}, "code_verifier": {"flow-verifier"},
	})
	require.Equal(t, http.StatusOK, rec.Code, "token status=%d body=%s", rec.Code, rec.Body.String())
	var tok struct {
		IDToken string `json:"id_token"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tok))
	parts := strings.Split(tok.IDToken, ".")
	require.Len(t, parts, 3)
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	var claims struct {
		AMR      []string `json:"amr"`
		ACR      string   `json:"acr"`
		AuthTime int64    `json:"auth_time"`
	}
	require.NoError(t, json.Unmarshal(raw, &claims))
	require.Equal(t, []string{"pwd", "otp"}, claims.AMR)
	require.Equal(t, "urn:asmita:aal2", claims.ACR)
	require.NotZero(t, claims.AuthTime, "auth_time missing from the id_token")

	// 034b §4 I5/I6 — TOTP leg: one funnel row for the session, and the ACR
	// pair value consistent across the session row and the session.created
	// payload (the enrolment round never finalizes, so this env has exactly
	// one session).
	require.Equal(t, 1, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.login.succeeded'`,
		e.tenantID), "exactly one funnel row for the session")
	require.Equal(t, 1, e.loginFactPair(t, "authn.v1.login.succeeded"))
	var sessACR string
	if err := e.sys.QueryRow(context.Background(),
		`SELECT acr FROM authn.sessions WHERE tenant_id = $1`,
		e.tenantID).Scan(&sessACR); err != nil {
		t.Fatalf("read session acr: %v", err)
	}
	require.Equal(t, "urn:asmita:aal2", sessACR, "session.acr must match the id_token")
	var createdACR string
	if err := e.sys.QueryRow(context.Background(),
		`SELECT payload->>'acr' FROM authn.outbox
		  WHERE tenant_id = $1 AND subject = 'authn.v1.session.created'`,
		e.tenantID).Scan(&createdACR); err != nil {
		t.Fatalf("read session.created acr: %v", err)
	}
	require.Equal(t, "urn:asmita:aal2", createdACR,
		"the session.created payload must carry the same pair value as the session")

	// I11 — in-tx audit, metadata-only payloads.
	for _, a := range []struct{ action, payload string }{
		{"authn.mfa.enrolled", `{"method":"totp"}`},
		{"authn.mfa.verified", `{"method":"totp"}`},
		{"authn.mfa.backup_codes_issued", `{"count":10}`},
	} {
		n := e.countAudit(t,
			`SELECT count(*) FROM audit.audit_log WHERE tenant_id=$1 AND action=$2 AND payload = $3::jsonb`,
			e.tenantID, a.action, a.payload)
		require.Equal(t, 1, n, "audit %s payload = %s", a.action, a.payload)
	}
	// Free of codes and secrets: no 8-digit run, no manual key in any MFA row.
	require.Zero(t, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log WHERE tenant_id=$1 AND action LIKE 'authn.mfa.%'
		 AND payload::text ~ '[0-9]{8}'`, e.tenantID))
	require.Zero(t, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log WHERE tenant_id=$1 AND action LIKE 'authn.mfa.%'
		 AND payload::text LIKE '%'||$2||'%'`, e.tenantID, strings.ReplaceAll(en.manual, " ", "")))
}

// I8 (032d §6): backup-code login — the TOTP path is deleted and one generated
// code verifies at A4 (mode=backup) with used_at set; the same code again is
// uniformly rejected (single-use); once the set is exhausted every code is
// rejected. The tenant's backup_codes.count is 2 so the whole sequence stays
// inside the shared 10/5-min second-factor limiter window (A4, A9b and A10 all
// ride it).
func TestMFABackupCodeLogin(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	setTenantPolicies(t, e, `{"mfa.required":"required","mfa.backup_codes.count":2}`)
	en := enrolMFA(t, e)
	require.Len(t, en.codes, 2)

	// Round 2 lands on A4 while the TOTP row still exists. The backup view is
	// fetched and its form action extracted FIRST — after the TOTP path is
	// deleted, a required-policy GET /mfa would redirect to enrolment. Then
	// the TOTP path goes away: only the backup factor remains.
	landing, reqID := driveToNextStep(t, e, startFlow(t, e, nil), nil)
	require.Contains(t, landing, "/mfa")
	action := backupForm(t, e, landing, reqID)
	if _, err := e.sys.Exec(context.Background(),
		`DELETE FROM authn.totp_secrets WHERE tenant_id=$1`, e.tenantID); err != nil {
		t.Fatalf("delete TOTP path: %v", err)
	}
	used := func() int {
		return e.countAuthn(t,
			`SELECT count(*) FROM authn.backup_codes WHERE tenant_id=$1 AND used_at IS NOT NULL`, e.tenantID)
	}
	// putBackAtA4 returns the row to the challenge step — a resubmitted A4
	// form for the same challenge (the store, not the step machine, must
	// reject a used code).
	putBackAtA4 := func() {
		t.Helper()
		if _, err := e.sys.Exec(context.Background(),
			`UPDATE authn.auth_requests SET step='mfa' WHERE tenant_id=$1 AND id=$2`,
			e.tenantID, reqID); err != nil {
			t.Fatalf("put back at A4: %v", err)
		}
	}
	// verify posts the extracted form: hidden authRequestID + mode + the code
	// field, to the action the rendered page carries.
	verify := func(code string) *httptest.ResponseRecorder {
		t.Helper()
		return e.do(http.MethodPost, action, e.browser(), url.Values{
			"authRequestID": {reqID}, "mode": {"backup"}, "code": {code},
		})
	}
	reject := func(code string) {
		t.Helper()
		rec := verify(code)
		require.Equal(t, http.StatusSeeOther, rec.Code, "reject status=%d body=%s", rec.Code, rec.Body.String())
		require.Contains(t, rec.Header().Get("Location"), "/mfa", "a rejected code must PRG back to A4")
		require.Equal(t, "mfa", e.stepOf(t, reqID), "a rejected code must not advance the step")
	}

	// One generated code ⇒ success → consent, used_at set.
	rec := verify(en.codes[0])
	require.Equal(t, http.StatusSeeOther, rec.Code, "backup verify status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "/consent")
	require.Equal(t, "consent", e.stepOf(t, reqID))
	require.Equal(t, 1, used())

	// Same code again ⇒ rejected (single-use), consuming nothing.
	putBackAtA4()
	reject(en.codes[0])
	require.Equal(t, 1, used())

	// Exhausted ⇒ uniform rejection: the remaining code works once, then
	// everything is rejected the same way.
	putBackAtA4()
	rec = verify(en.codes[1])
	require.Equal(t, http.StatusSeeOther, rec.Code, "second code status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "/consent")
	require.Equal(t, 2, used(), "both codes consumed")

	putBackAtA4()
	reject(en.codes[1]) // used again
	reject("00000000")  // never issued — the same uniform rejection
	require.Equal(t, 2, used())
}

// I9 (032d §6): MFA off (the shipped default) — A2 goes straight to consent:
// no /mfa redirect and no MFA step on the row.
func TestMFAPolicyOffSkipsMFA(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	// No tenant_config row: the registry default mfa.required=off applies.
	landing, reqID := driveToNextStep(t, e, startFlow(t, e, nil), nil)
	require.Contains(t, landing, "/consent")
	require.NotContains(t, landing, "/mfa")
	require.Equal(t, "consent", e.stepOf(t, reqID))
}

// I10 (032d §6, production composition): over the HTTP-enrolled rows the raw
// ciphertext is not the plaintext secret and every backup hash carries the
// argon2 PHC prefix — never the digits. (The keystore.Open round-trip lives in
// modules/authn/internal/mfa, where the keystore package is importable.)
func TestMFASealingAtRest(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	setTenantPolicies(t, e, `{"mfa.required":"required"}`)
	en := enrolMFA(t, e)

	plain := strings.ReplaceAll(en.manual, " ", "")
	var sealed string
	if err := e.owner.QueryRow(context.Background(),
		`SELECT secret_encrypted FROM authn.totp_secrets WHERE tenant_id=$1`, e.tenantID).
		Scan(&sealed); err != nil {
		t.Fatalf("read secret_encrypted: %v", err)
	}
	require.NotEqual(t, plain, sealed, "secret_encrypted equals the plaintext secret")
	require.NotContains(t, sealed, plain, "secret_encrypted leaks the plaintext secret")

	var hash string
	if err := e.owner.QueryRow(context.Background(),
		`SELECT code_hash FROM authn.backup_codes WHERE tenant_id=$1 ORDER BY created_at LIMIT 1`,
		e.tenantID).Scan(&hash); err != nil {
		t.Fatalf("read code_hash: %v", err)
	}
	require.True(t, strings.HasPrefix(hash, "$argon2"), "code_hash = %q, want an $argon2 PHC prefix", hash)
	require.NotContains(t, hash, en.codes[0], "code_hash contains the plaintext code")
}

// I12 (032d §6): the second-factor limiter — one bucket per tenant‖subject
// shared by A4/A9b/A10 (10 in 5 min). The enrolment already spent four hits,
// so the A4 challenge 303s until the bucket empties and the next POST answers
// 429 with Retry-After: 300 — writing nothing (attempts stay at the allowed
// count, the step never moves), and the window keeps it limited.
func TestMFALimiter(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	setTenantPolicies(t, e, `{"mfa.required":"required"}`)
	en := enrolMFA(t, e)

	landing, reqID := driveToNextStep(t, e, startFlow(t, e, nil), nil)
	require.Contains(t, landing, "/mfa")

	allowed := 0
	limited := false
	for i := 0; i < 10 && !limited; i++ {
		rec := e.do(http.MethodPost, landing, e.browser(), url.Values{
			"authRequestID": {reqID}, "code": {totpCode(t, en.manual, 1000)},
		})
		if rec.Code == http.StatusTooManyRequests {
			require.Equal(t, "300", rec.Header().Get("Retry-After"))
			limited = true
			break
		}
		require.Equal(t, http.StatusSeeOther, rec.Code,
			"attempt %d status=%d body=%s", i+1, rec.Code, rec.Body.String())
		allowed++
	}
	require.True(t, limited, "the limiter never fired within 10 A4 POSTs")
	require.Equal(t, allowed, e.countAuthn(t,
		`SELECT attempts FROM authn.auth_requests WHERE tenant_id=$1 AND id=$2`, e.tenantID, reqID),
		"only the allowed POSTs may write attempts")
	require.Equal(t, "mfa", e.stepOf(t, reqID))

	// The window has not elapsed: the very next POST is still limited.
	rec := e.do(http.MethodPost, landing, e.browser(), url.Values{
		"authRequestID": {reqID}, "code": {totpCode(t, en.manual, 1000)},
	})
	require.Equal(t, http.StatusTooManyRequests, rec.Code)

	// F4 (034b §3.1): the A4 limiter 429 also writes the login row — the only
	// second-factor site that passes the auth request id and the identifier
	// fingerprint (A9b/A10 are self-service throttles with no login row) — with
	// a paired fact. Two 429s happened above (the loop's and the trailing
	// still-limited POST), so two rows; the throttle writes no attempt columns.
	require.Equal(t, 2, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.login.failed'
		    AND payload->>'reason' = 'rate_limited'
		    AND payload ? 'identifier_fp'`,
		e.tenantID), "each A4 limiter 429 writes one rate_limited row with the fingerprint")
	require.Equal(t, 2, e.countAuthn(t,
		`SELECT count(*) FROM authn.outbox
		  WHERE tenant_id = $1 AND subject = 'authn.v1.login.failed'
		    AND payload->>'reason' = 'rate_limited'`,
		e.tenantID), "each rate_limited row is paired in the outbox")
	require.Equal(t,
		e.countAuthn(t,
			`SELECT count(*) FROM authn.outbox
			  WHERE tenant_id = $1 AND subject = 'authn.v1.login.failed'`,
			e.tenantID),
		e.loginFactPair(t, "authn.v1.login.failed"),
		"every failed fact must share its event_id with one audit row")
}

// I13 (032d §6): required + totp.enabled=false is deny-closed — the A2 success
// path answers a terminal 500, the row never reaches consent (or any MFA
// step), and the lockout is logged with the tenant (never the password).
func TestMFAMisconfigDenyClosed(t *testing.T) {
	var logBuf bytes.Buffer
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false, logOut: &logBuf})
	setTenantPolicies(t, e, `{"mfa.required":"required","mfa.totp.enabled":false}`)

	loginURL := startFlow(t, e, nil)
	reqID := loginURL.Query().Get("authRequestID")
	target := loginURL.RequestURI()
	rec := e.do(http.MethodGet, target, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code, "A1 status=%d body=%s", rec.Code, rec.Body.String())
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"continue"}, "identifier": {e.loginIdentifier},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "continue status=%d body=%s", rec.Code, rec.Body.String())
	target = pathOf(t, rec.Header().Get("Location"))
	rec = e.do(http.MethodGet, target, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code, "A2 status=%d body=%s", rec.Code, rec.Body.String())

	// Password OK → the D10 misconfig gate: terminal 500, no proof written.
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"verify"}, "password": {e.loginPassword},
	})
	require.Equal(t, http.StatusInternalServerError, rec.Code,
		"a misconfigured tenant must be denied closed, body=%s", rec.Body.String())
	require.Contains(t, logBuf.String(), "mfa required but totp disabled")
	require.NotContains(t, logBuf.String(), e.loginPassword)

	// The request never reached consent (or any MFA step).
	require.Equal(t, "credential", e.stepOf(t, reqID))
}

// I14 (032d §6): production wiring — the three MFA routes dispatch through
// mount → the Flows handler (200 + the page's own marker), never a 404/501 or
// the login stub, under the production loginStub:false posture.
func TestMFAProductionWiring(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	seed := func(step string) string {
		t.Helper()
		id := "mfa-wire-" + step + "-" + uuid.NewString()[:8]
		if _, err := e.sys.Exec(context.Background(), `INSERT INTO authn.auth_requests
			(tenant_id, region, id, client_id, subject, identifier, response_type, redirect_uri,
			 scopes, state, nonce, code_challenge, code_challenge_method, prompt, amr,
			 expires_at, step)
			VALUES ($1,$2,$3,$4,'it-wiring','it-wiring@example.test','code',$5,
			 ARRAY['openid']::text[],'st-wire','n-wire',$6,'S256','none',ARRAY['pwd']::text[],
			 now() + interval '10 minutes', $7)`,
			e.tenantID, e.region, id, webClientID, authnRedirect, s256("flow-wire"), step); err != nil {
			t.Fatalf("seed step %s: %v", step, err)
		}
		return id
	}
	for _, tc := range []struct{ step, route, marker string }{
		{"mfa", "/mfa", `autocomplete="one-time-code"`},
		{"enrol_totp", "/register/mfa", `data:image/png;base64,`},
		{"enrol_codes", "/register/backup-codes", "Generate codes"},
	} {
		id := seed(tc.step)
		rec := e.do(http.MethodGet, "/t/"+e.slug+tc.route+"?authRequestID="+id, nil, nil)
		require.Equal(t, http.StatusOK, rec.Code,
			"%s status=%d body=%s", tc.route, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), tc.marker, tc.route)
	}
}
