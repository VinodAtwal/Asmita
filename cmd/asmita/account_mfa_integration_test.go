//go:build integration

// 033 §6 integration proofs for the account MFA surfaces (B6/B7), the
// remember-device skip (A4) and the audit PII boundary. Same composition and
// browser-shaped driving as session_bootstrap_integration_test.go.
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/VinodAtwal/Asmita/modules/authn"
	"github.com/VinodAtwal/Asmita/modules/directory"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// accountSession drives a plain sign-in (MFA off) and returns the request
// Cookie header for the account surface.
func accountSession(t *testing.T, e *oidcEnv) map[string]string {
	t.Helper()
	rec, _ := driveSignIn(t, e, signInOpts{})
	c := cookieNamed(rec.Result().Cookies(), "asmita_session")
	require.NotNil(t, c, "no session cookie")
	return sessionCookieHeader(c.Value)
}

// withOrigin adds the same-origin header to a request header map.
func withOrigin(hdr map[string]string) map[string]string {
	out := map[string]string{"Origin": "https://id.test"}
	for k, v := range hdr {
		out[k] = v
	}
	return out
}

// accountURL is the tenant-relative account path.
func accountURL(e *oidcEnv, p string) string { return "/t/" + e.slug + p }

// enrolAuthenticator drives B6's set-up wizard and returns the manual key.
func enrolAuthenticator(t *testing.T, e *oidcEnv, cookie map[string]string) string {
	t.Helper()
	page := accountURL(e, "/account/authenticator")
	rec := e.do(http.MethodGet, page+"?setup=on", cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code, "setup status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "data:image/png;base64,")
	m := manualKeyRe.FindStringSubmatch(rec.Body.String())
	require.NotNil(t, m, "manual key not found: %s", rec.Body.String())

	rec = e.do(http.MethodPost, page, withOrigin(cookie), url.Values{
		"action": {"verify"}, "code": {totpCode(t, m[1], 0)},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "verify status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "done=enrolled")
	return m[1]
}

// driveSignInTOTP drives A1 → A2 → A4 (live code) → A5 allow and returns the
// finalize recorder for a tenant that requires a second factor.
func driveSignInTOTP(t *testing.T, e *oidcEnv, manual string, o signInOpts) (*httptest.ResponseRecorder, string) {
	t.Helper()
	landing, reqID := signInLanding(t, e, o)
	require.Contains(t, landing, "/mfa", "expected an A4 challenge landing, got %s", landing)
	rec := e.do(http.MethodPost, landing, e.browser(), url.Values{
		"authRequestID": {reqID}, "code": {totpCode(t, manual, 0)},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "A4 status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "/consent")
	return allowConsent(t, e, reqID), reqID
}

// auditPayloads returns the payload JSON of every audit row for the tenant with
// the given action, newest first.
func auditPayloads(t *testing.T, e *oidcEnv, action string) []string {
	t.Helper()
	rows, err := e.owner.Query(context.Background(), `
SELECT coalesce(payload::text, '') FROM audit.audit_log
WHERE tenant_id=$1 AND action=$2 ORDER BY occurred_at DESC`, e.tenantID, action)
	require.NoError(t, err, "audit payload query")
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		require.NoError(t, rows.Scan(&p))
		out = append(out, p)
	}
	require.NoError(t, rows.Err())
	return out
}

// I8 (033 §6.2): B6 round-trip — off → set up → live code → enrolled status.
func TestAuthenticatorEnrolFromAccount(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	cookie := accountSession(t, e)
	page := accountURL(e, "/account/authenticator")

	rec := e.do(http.MethodGet, page, cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code, "status page=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "Authenticator app")
	require.Contains(t, rec.Body.String(), "a-status__label\">off</span>")
	require.Contains(t, rec.Body.String(), ">Set up</a>")

	enrolAuthenticator(t, e, cookie)

	rec = e.do(http.MethodGet, page+"?done=enrolled", cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code, "enrolled page=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "a-status__label\">on</span>")
	require.Contains(t, rec.Body.String(), "Authenticator app set up.")
	require.Contains(t, rec.Body.String(), "· since ")
}

// I9 (033 §6.2): B6 remove — fresh auth time removes directly; a stale one
// interposes the A13 step-up, whose failure is generic and whose success
// re-authenticates the session and lets the remove through.
func TestAuthenticatorRemoveStepUp(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	cookie := accountSession(t, e)
	page := accountURL(e, "/account/authenticator")
	ctx := context.Background()

	// Fresh AuthTime ⇒ direct remove + in-tx audit.
	enrolAuthenticator(t, e, cookie)
	rec := e.do(http.MethodPost, page, withOrigin(cookie), url.Values{"action": {"remove"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "remove status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "done=removed")
	require.Equal(t, 1, e.countAudit(t, `
SELECT count(*) FROM audit.audit_log WHERE tenant_id=$1 AND action='authn.mfa.removed'`,
		e.tenantID), "authn.mfa.removed must be recorded")
	require.Equal(t, 0, e.countAuthn(t, `
SELECT count(*) FROM authn.totp_secrets WHERE tenant_id=$1 AND verified_at IS NOT NULL`,
		e.tenantID), "the enrolment must be gone")

	// Stale AuthTime ⇒ step-up.
	enrolAuthenticator(t, e, cookie)
	_, err := e.sys.Exec(ctx, `
UPDATE authn.sessions SET authenticated_at = now() - interval '10 minutes'
WHERE tenant_id=$1 AND subject=$2`, e.tenantID, authn.SeedSubject)
	require.NoError(t, err, "backdate authenticated_at")

	rec = e.do(http.MethodPost, page, withOrigin(cookie), url.Values{"action": {"remove"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "stale remove status=%d", rec.Code)
	require.Contains(t, rec.Header().Get("Location"), "stepup=totp_disable")

	rec = e.do(http.MethodGet, page+"?stepup=totp_disable", cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code, "modal page=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "id=\"stepup-modal\"")
	require.Contains(t, rec.Body.String(), " open>")
	require.Contains(t, rec.Body.String(), "Confirm it&#39;s you before removing your authenticator app")

	// Wrong password ⇒ the same modal with the fixed generic failure copy.
	reauth := accountURL(e, "/reauth")
	rec = e.do(http.MethodPost, reauth, withOrigin(cookie), url.Values{
		"action": {"totp_disable"}, "resume": {"/account/authenticator"}, "password": {"nope"},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "wrong pw status=%d", rec.Code)
	require.Contains(t, rec.Header().Get("Location"), "stepup=totp_disable")
	require.Contains(t, rec.Header().Get("Location"), "reauth_error=1")
	rec = e.do(http.MethodGet, page+"?stepup=totp_disable&reauth_error=1", cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "That didn&#39;t work. Check your password and try again.")
	require.NotContains(t, rec.Body.String(), "nope", "the failure copy must never echo input")

	// Correct password ⇒ re-authenticated + stepup=done.
	rec = e.do(http.MethodPost, reauth, withOrigin(cookie), url.Values{
		"action": {"totp_disable"}, "resume": {"/account/authenticator"}, "password": {e.loginPassword},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "right pw status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "stepup=done")
	payloads := auditPayloads(t, e, "authn.session.step_up")
	require.NotEmpty(t, payloads, "authn.session.step_up must be recorded")
	var p map[string]any
	require.NoError(t, json.Unmarshal([]byte(payloads[0]), &p))
	require.Equal(t, "totp_disable", p["action"])

	// The remove now succeeds.
	rec = e.do(http.MethodPost, page, withOrigin(cookie), url.Values{"action": {"remove"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "post-stepup remove status=%d", rec.Code)
	require.Contains(t, rec.Header().Get("Location"), "done=removed")
}

// I17 (032ed §13): the ActionTOTPSetup gate end to end (§18 Q5 = A) — a stale
// AuthTime is challenged BEFORE ConfirmEnrolment, so a live code never enrolls
// the factor on its own; the password re-auth unlocks it. Mirrors
// TestAuthenticatorRemoveStepUp for the setup direction (032ed §18 Q5: the one
// new test the gate requires).
func TestAuthenticatorSetupStepUp(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	cookie := accountSession(t, e)
	page := accountURL(e, "/account/authenticator")
	ctx := context.Background()

	// Begin enrolment: the wizard GET creates the pending secret.
	rec := e.do(http.MethodGet, page+"?setup=on", cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code, "setup status=%d body=%s", rec.Code, rec.Body.String())
	m := manualKeyRe.FindStringSubmatch(rec.Body.String())
	require.Len(t, m, 2, "manual key missing from the setup page")

	// Stale AuthTime: this session authenticated 10 minutes ago.
	_, err := e.sys.Exec(ctx, `
UPDATE authn.sessions SET authenticated_at = now() - interval '10 minutes'
WHERE tenant_id=$1 AND subject=$2`, e.tenantID, authn.SeedSubject)
	require.NoError(t, err, "backdate the session")

	// A live code is NOT enough: the gate answers first and nothing enrolls.
	rec = e.do(http.MethodPost, page, withOrigin(cookie), url.Values{
		"action": {"verify"}, "code": {totpCode(t, m[1], 0)},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "verify status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "stepup=totp_setup")
	require.Equal(t, 0, e.countAuthn(t, `
SELECT count(*) FROM authn.totp_secrets WHERE tenant_id=$1 AND verified_at IS NOT NULL`,
		e.tenantID), "the factor must not be enrolled before the step-up")

	// The password re-auth unlocks the pending action.
	rec = e.do(http.MethodPost, accountURL(e, "/reauth"), withOrigin(cookie), url.Values{
		"action": {"totp_setup"}, "resume": {"/account/authenticator"}, "password": {e.loginPassword},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "reauth status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "stepup=done")

	// The same verify now completes the enrolment.
	rec = e.do(http.MethodPost, page, withOrigin(cookie), url.Values{
		"action": {"verify"}, "code": {totpCode(t, m[1], 0)},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "verify status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "done=enrolled")
	require.Equal(t, 1, e.countAuthn(t, `
SELECT count(*) FROM authn.totp_secrets WHERE tenant_id=$1 AND verified_at IS NOT NULL`,
		e.tenantID), "the factor must be enrolled after the step-up")
}

// I11 (033 §6.2): the lock-out guard — a required tenant cannot remove its last
// factor while no backup codes exist.
func TestAuthenticatorRemoveLockOutGuard(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	setTenantPolicies(t, e, `{"mfa.required":"required"}`)
	ctx := context.Background()

	en := enrolMFA(t, e)
	// Drop the codes A10 generated so the TOTP factor is the last one.
	_, err := e.sys.Exec(ctx, `DELETE FROM authn.backup_codes WHERE tenant_id=$1 AND user_id=$2`,
		e.tenantID, authn.SeedSubject)
	require.NoError(t, err)

	rec, _ := driveSignInTOTP(t, e, en.manual, signInOpts{})
	c := cookieNamed(rec.Result().Cookies(), "asmita_session")
	require.NotNil(t, c)
	cookie := sessionCookieHeader(c.Value)
	page := accountURL(e, "/account/authenticator")

	rec = e.do(http.MethodPost, page, withOrigin(cookie), url.Values{"action": {"remove"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "guarded remove status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "error=last_factor")
	require.Equal(t, 1, e.countAuthn(t, `
SELECT count(*) FROM authn.totp_secrets WHERE tenant_id=$1 AND verified_at IS NOT NULL`,
		e.tenantID), "the factor must survive the guard")

	rec = e.do(http.MethodGet, page+"?error=last_factor", cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "Generate backup codes first.")
	require.Contains(t, rec.Body.String(), "/account/backup-codes")

	// Generating codes on B7 unlocks the remove.
	rec = e.do(http.MethodPost, accountURL(e, "/account/backup-codes"), withOrigin(cookie),
		url.Values{"action": {"generate"}})
	require.Equal(t, http.StatusOK, rec.Code, "generate status=%d body=%s", rec.Code, rec.Body.String())
	require.NotNil(t, codesRe.FindStringSubmatch(rec.Body.String()))

	rec = e.do(http.MethodPost, page, withOrigin(cookie), url.Values{"action": {"remove"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "unlocked remove status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "done=removed")
}

// I12 (033 §6.2): B7 generate / display-once / ack / regenerate.
func TestBackupCodesGenerateAckRegenerate(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	cookie := accountSession(t, e)
	page := accountURL(e, "/account/backup-codes")
	ctx := context.Background()

	// Empty state.
	rec := e.do(http.MethodGet, page, cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code, "empty status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "Generate codes")

	// Generate ⇒ the plaintext grid once.
	rec = e.do(http.MethodPost, page, withOrigin(cookie), url.Values{"action": {"generate"}})
	require.Equal(t, http.StatusOK, rec.Code, "generate status=%d body=%s", rec.Code, rec.Body.String())
	g := codesRe.FindStringSubmatch(rec.Body.String())
	require.NotNil(t, g, "code grid not found: %s", rec.Body.String())
	first := strings.Split(g[1], "\n")
	require.Len(t, first, 10, "the shipped default count")

	// A later GET is the placeholder, never the codes (F11).
	rec = e.do(http.MethodGet, page, cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "Codes already generated — you won't see them again.")
	require.Contains(t, rec.Body.String(), "generated · saved: no")
	require.Nil(t, codesRe.FindStringSubmatch(rec.Body.String()), "a GET must never re-render codes")

	// done without the ack re-renders with the field error.
	rec = e.do(http.MethodPost, page, withOrigin(cookie), url.Values{"action": {"done"}})
	require.Equal(t, http.StatusOK, rec.Code, "done-no-ack status=%d", rec.Code)
	require.Contains(t, rec.Body.String(), "Tick the box to confirm you saved your codes.")

	// done with the ack persists it.
	rec = e.do(http.MethodPost, page, withOrigin(cookie), url.Values{"action": {"done"}, "ack": {"on"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "done status=%d body=%s", rec.Code, rec.Body.String())
	rec = e.do(http.MethodGet, page, cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "generated · saved: yes")
	require.Equal(t, 0, e.countAuthn(t, `
SELECT count(*) FROM authn.backup_codes
WHERE tenant_id=$1 AND user_id=$2 AND used_at IS NULL AND acknowledged_at IS NULL`,
		e.tenantID, authn.SeedSubject), "every active code must be acknowledged")

	// Regenerate with a stale auth time ⇒ step-up, then a fresh set.
	_, err := e.sys.Exec(ctx, `
UPDATE authn.sessions SET authenticated_at = now() - interval '10 minutes'
WHERE tenant_id=$1 AND subject=$2`, e.tenantID, authn.SeedSubject)
	require.NoError(t, err)
	rec = e.do(http.MethodPost, page, withOrigin(cookie), url.Values{"action": {"regenerate"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "stale regenerate status=%d", rec.Code)
	require.Contains(t, rec.Header().Get("Location"), "stepup=backup_codes_regen")

	rec = e.do(http.MethodPost, accountURL(e, "/reauth"), withOrigin(cookie), url.Values{
		"action": {"backup_codes_regen"}, "resume": {"/account/backup-codes"}, "password": {e.loginPassword},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "reauth status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "stepup=done")

	rec = e.do(http.MethodPost, page, withOrigin(cookie), url.Values{"action": {"regenerate"}})
	require.Equal(t, http.StatusOK, rec.Code, "regenerate status=%d body=%s", rec.Code, rec.Body.String())
	g2 := codesRe.FindStringSubmatch(rec.Body.String())
	require.NotNil(t, g2, "regenerated grid not found: %s", rec.Body.String())
	second := strings.Split(g2[1], "\n")
	sort.Strings(first)
	sort.Strings(second)
	require.NotEqual(t, first, second, "regenerate must mint a fresh set")

	// Reset-by-replace: the new set is unacknowledged again.
	require.Equal(t, 10, e.countAuthn(t, `
SELECT count(*) FROM authn.backup_codes
WHERE tenant_id=$1 AND user_id=$2 AND used_at IS NULL AND acknowledged_at IS NULL`,
		e.tenantID, authn.SeedSubject), "regenerate must reset the acknowledgement")

	payloads := auditPayloads(t, e, "authn.mfa.backup_codes_issued")
	require.GreaterOrEqual(t, len(payloads), 2, "each issue must be audited")
	var p map[string]any
	require.NoError(t, json.Unmarshal([]byte(payloads[0]), &p))
	require.EqualValues(t, 10, p["count"])
}

// I13 (033 §6.2): A10 coherence — the login-flow ack is the same persisted flag
// B7 reads.
func TestBackupCodesSavedFromEnrolment(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	setTenantPolicies(t, e, `{"mfa.required":"required"}`)
	en := enrolMFA(t, e)

	rec, _ := driveSignInTOTP(t, e, en.manual, signInOpts{})
	c := cookieNamed(rec.Result().Cookies(), "asmita_session")
	require.NotNil(t, c)

	rec = e.do(http.MethodGet, accountURL(e, "/account/backup-codes"), sessionCookieHeader(c.Value), nil)
	require.Equal(t, http.StatusOK, rec.Code, "B7 status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "generated · saved: yes")
}

// I14 (033 §6.2): remember-device — the A4 opt-in mints the cookie, the next
// sign-in skips only the challenge, and the skip is bound to tenant+subject and
// disabled by a zero window.
func TestRememberDeviceSkip(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	setTenantPolicies(t, e, `{"mfa.required":"required"}`)
	ctx := context.Background()

	en := enrolMFA(t, e)

	// First sign-in: A4 renders the opt-in (default 8h window).
	landing, reqID := signInLanding(t, e, signInOpts{})
	require.Contains(t, landing, "/mfa", "expected the challenge, got %s", landing)
	rec := e.do(http.MethodGet, landing, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code, "A4 status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "Remember this device")
	require.Contains(t, rec.Body.String(), `name="remember" value="1"`)
	require.Contains(t, rec.Body.String(), "Skip this check on this device for up to 8 hours.")

	rec = e.do(http.MethodPost, landing, e.browser(), url.Values{
		"authRequestID": {reqID}, "code": {totpCode(t, en.manual, 0)}, "remember": {"1"},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "A4 verify status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "/consent")
	remember := cookieNamed(rec.Result().Cookies(), "asmita_mfa_remember")
	require.NotNil(t, remember, "remember=1 must mint the cookie, got %v", rec.Header().Values("Set-Cookie"))
	require.Positive(t, remember.MaxAge)
	require.Equal(t, 1, e.countAudit(t, `
SELECT count(*) FROM audit.audit_log WHERE tenant_id=$1 AND action='authn.mfa.remember_device_issued'`,
		e.tenantID), "the issue must be audited")

	// Second sign-in with the cookie skips A4 and lands on consent.
	landing2, reqID2 := signInLanding(t, e, signInOpts{
		cookie: "asmita_mfa_remember=" + remember.Value,
	})
	require.Contains(t, landing2, "/consent", "a remembered device must skip the challenge, got %s", landing2)
	require.Equal(t, "consent", e.stepOf(t, reqID2))
	require.Equal(t, 1, e.countAudit(t, `
SELECT count(*) FROM audit.audit_log WHERE tenant_id=$1 AND action='authn.mfa.remember_device_used'`,
		e.tenantID), "the skip must be audited")

	// The issued session is honest about what was proven (AAL1, pwd only).
	final := allowConsent(t, e, reqID2)
	c := cookieNamed(final.Result().Cookies(), "asmita_session")
	require.NotNil(t, c)
	var aal int
	var amr []string
	var acr *string
	require.NoError(t, e.sys.QueryRow(ctx, `
SELECT aal, amr, acr FROM authn.sessions WHERE tenant_id=$1 AND id=$2`,
		e.tenantID, c.Value).Scan(&aal, &amr, &acr))
	require.Equal(t, 1, aal, "a skipped challenge must not claim AAL2")
	require.Equal(t, []string{"pwd"}, amr)
	require.NotNil(t, acr)
	require.Equal(t, "urn:asmita:acr:pwd", *acr)

	// A different, unenrolled subject on the same browser is never skipped.
	subjectC := uuid.NewString()
	identC := "c-" + uuid.NewString()[:8] + "@example.test"
	passC := "correct-horse-battery-staple-c"
	tnt := directorycontract.Tenant{ID: e.tenantID, Region: e.region}
	require.NoError(t, directory.NewProvisioner(e.sys).EnsureSeedUser(ctx, tnt, subjectC))
	require.NoError(t, seedSignInCredential(ctx, e.sys, tnt, subjectC, identC, passC))
	e.loginIdentifier, e.loginPassword = identC, passC
	landingC, reqIDC := signInLanding(t, e, signInOpts{
		cookie: "asmita_mfa_remember=" + remember.Value,
	})
	require.Contains(t, landingC, "/register/mfa",
		"an unenrolled subject must be interposed onto enrolment, got %s", landingC)
	require.Equal(t, "enrol_totp", e.stepOf(t, reqIDC))

	// A zero remember window: no opt-in rendered, no cookie minted, and the
	// previous cookie does not skip (the envelope is tenant+subject bound).
	eB := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	setTenantPolicies(t, eB, `{"mfa.required":"required","mfa.remember_seconds":0}`)
	subjectB := uuid.NewString()
	identB := "b-" + uuid.NewString()[:8] + "@example.test"
	passB := "correct-horse-battery-staple-b"
	tntB := directorycontract.Tenant{ID: eB.tenantID, Region: eB.region}
	require.NoError(t, directory.NewProvisioner(eB.sys).EnsureSeedUser(ctx, tntB, subjectB))
	require.NoError(t, seedSignInCredential(ctx, eB.sys, tntB, subjectB, identB, passB))
	eB.loginIdentifier, eB.loginPassword = identB, passB
	enB := enrolMFA(t, eB)

	landingB, reqIDB := signInLanding(t, eB, signInOpts{
		cookie: "asmita_mfa_remember=" + remember.Value,
	})
	require.Contains(t, landingB, "/mfa",
		"a zero window must not skip the challenge, got %s", landingB)
	rec = eB.do(http.MethodGet, landingB, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotContains(t, rec.Body.String(), "Remember this device",
		"remember_seconds=0 must hide the opt-in")
	rec = eB.do(http.MethodPost, landingB, eB.browser(), url.Values{
		"authRequestID": {reqIDB}, "code": {totpCode(t, enB.manual, 0)}, "remember": {"1"},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "A4 status=%d body=%s", rec.Code, rec.Body.String())
	require.Nil(t, cookieNamed(rec.Result().Cookies(), "asmita_mfa_remember"),
		"a zero window must never mint the cookie")
}

// I18 (033 §6.2): the notice/state query parameters are render-only — no GET
// mutates the enrolment, the codes or the session.
func TestAccountGetParametersDoNotMutate(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	cookie := accountSession(t, e)
	ctx := context.Background()

	enrolAuthenticator(t, e, cookie)
	rec := e.do(http.MethodPost, accountURL(e, "/account/backup-codes"), withOrigin(cookie),
		url.Values{"action": {"generate"}})
	require.Equal(t, http.StatusOK, rec.Code, "generate status=%d body=%s", rec.Code, rec.Body.String())

	snapshot := func() string {
		var totp, codes, sessions int
		var secretUpdated time.Time
		require.NoError(t, e.sys.QueryRow(ctx, `
SELECT count(*), coalesce(max(updated_at), 'epoch') FROM authn.totp_secrets
WHERE tenant_id=$1 AND verified_at IS NOT NULL`, e.tenantID).Scan(&totp, &secretUpdated))
		require.NoError(t, e.sys.QueryRow(ctx, `
SELECT count(*) FROM authn.backup_codes WHERE tenant_id=$1 AND used_at IS NULL`,
			e.tenantID).Scan(&codes))
		require.NoError(t, e.sys.QueryRow(ctx, `
SELECT count(*) FROM authn.sessions WHERE tenant_id=$1 AND active`,
			e.tenantID).Scan(&sessions))
		return strings.Join([]string{
			strconv.Itoa(totp), secretUpdated.UTC().Format(time.RFC3339Nano),
			strconv.Itoa(codes), strconv.Itoa(sessions),
		}, "|")
	}

	before := snapshot()

	for _, target := range []string{
		accountURL(e, "/account/authenticator") + "?stepup=done",
		accountURL(e, "/account/authenticator") + "?done=removed",
		accountURL(e, "/account/backup-codes") + "?stepup=done",
		accountURL(e, "/logout") + "?state=signed_out",
	} {
		rec := e.do(http.MethodGet, target, cookie, nil)
		require.Equal(t, http.StatusOK, rec.Code, "%s status=%d body=%s", target, rec.Code, rec.Body.String())
	}

	require.Equal(t, before, snapshot(), "a render-only GET must not mutate state")

	// ?stepup=done renders the fixed success notice.
	rec = e.do(http.MethodGet, accountURL(e, "/account/authenticator")+"?stepup=done", cookie, nil)
	require.Contains(t, rec.Body.String(), "Confirmed. Continue your action.")
}

// I18b (033 §6.2): the set-up wizard is create-if-absent — a repeat GET leaves
// the pending row and its QR exactly as they were.
func TestAuthenticatorSetupRepeatIsNoOp(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	cookie := accountSession(t, e)
	page := accountURL(e, "/account/authenticator")
	ctx := context.Background()

	pending := func() (string, time.Time) {
		var secret string
		var updated time.Time
		require.NoError(t, e.sys.QueryRow(ctx, `
SELECT secret_encrypted, updated_at FROM authn.totp_secrets
WHERE tenant_id=$1 AND verified_at IS NULL`, e.tenantID).Scan(&secret, &updated))
		return secret, updated
	}

	rec := e.do(http.MethodGet, page+"?setup=on", cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code, "first setup=%d body=%s", rec.Code, rec.Body.String())
	firstSecret, firstUpdated := pending()
	m1 := manualKeyRe.FindStringSubmatch(rec.Body.String())
	require.NotNil(t, m1)

	rec = e.do(http.MethodGet, page+"?setup=on", cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code, "second setup=%d body=%s", rec.Code, rec.Body.String())
	secondSecret, secondUpdated := pending()
	m2 := manualKeyRe.FindStringSubmatch(rec.Body.String())
	require.NotNil(t, m2)

	require.Equal(t, firstSecret, secondSecret, "a repeat GET must not rotate the pending secret")
	require.True(t, firstUpdated.Equal(secondUpdated), "a repeat GET must not touch the pending row")
	require.Equal(t, m1[1], m2[1], "a repeat GET must render the same manual key")
}

// I19 (033 §6.2): the audit PII boundary — every payload parses as JSON and
// carries no secret material.
func TestAuditPayloadsCarryNoSecrets(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	setTenantPolicies(t, e, `{"mfa.required":"required"}`)
	ctx := context.Background()

	en := enrolMFA(t, e)
	rec, _ := driveSignInTOTP(t, e, en.manual, signInOpts{})
	c := cookieNamed(rec.Result().Cookies(), "asmita_session")
	require.NotNil(t, c)
	cookie := sessionCookieHeader(c.Value)

	// A step-up and a logout add the remaining new actions.
	_, err := e.sys.Exec(ctx, `
UPDATE authn.sessions SET authenticated_at = now() - interval '10 minutes'
WHERE tenant_id=$1 AND subject=$2`, e.tenantID, authn.SeedSubject)
	require.NoError(t, err)
	rec = e.do(http.MethodPost, accountURL(e, "/reauth"), withOrigin(cookie), url.Values{
		"action": {"totp_disable"}, "resume": {"/account/authenticator"}, "password": {e.loginPassword},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "reauth status=%d body=%s", rec.Code, rec.Body.String())
	rec = e.do(http.MethodPost, accountURL(e, "/logout"), withOrigin(cookie), url.Values{})
	require.Equal(t, http.StatusSeeOther, rec.Code, "logout status=%d body=%s", rec.Code, rec.Body.String())

	rows, err := e.owner.Query(ctx, `
SELECT action, coalesce(payload::text, '') FROM audit.audit_log
WHERE tenant_id=$1 AND action IN (
  'authn.session.step_up','authn.session.ended','authn.mfa.removed',
  'authn.mfa.backup_codes_issued','authn.mfa.remember_device_issued',
  'authn.mfa.remember_device_used')`, e.tenantID)
	require.NoError(t, err, "audit query")
	defer rows.Close()

	forbidden := []string{
		e.loginPassword,
		strings.ReplaceAll(en.manual, " ", ""),
		en.manual,
		c.Value,
		"secret_encrypted",
		"phc$",
		"$argon2",
		"cookie",
		"password",
	}
	for _, code := range en.codes {
		forbidden = append(forbidden, code)
	}

	seen := map[string]bool{}
	for rows.Next() {
		var action, payload string
		require.NoError(t, rows.Scan(&action, &payload))
		seen[action] = true
		if payload != "" {
			require.True(t, json.Valid([]byte(payload)),
				"%s payload is not JSON: %q", action, payload)
		}
		for _, f := range forbidden {
			require.NotContains(t, payload, f, "%s payload leaks %q: %s", action, f, payload)
		}
	}
	require.NoError(t, rows.Err())
	for _, want := range []string{
		"authn.session.step_up", "authn.session.ended", "authn.mfa.backup_codes_issued",
	} {
		require.True(t, seen[want], "expected an %s audit row (got %v)", want, seen)
	}
}
