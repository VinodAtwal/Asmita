//go:build integration

package main

// 032eb §10 integration proofs for password recovery (A11/A12 + the post-reset
// containment). Everything runs the REAL composition — gateway router → mount →
// Flows → recovery engine → authn.recovery_codes → directory SetPassword →
// Postgres — and, for the round-trip, the REAL SMTP transport against Mailpit
// (`spec.md` §5.1 `A-recovery`).

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/VinodAtwal/Asmita/modules/directory"
)

// mailpitBase is the dev mail catcher's HTTP API (deployments/compose). The
// proofs skip when it is unreachable, the same way the DB proofs skip without
// DATABASE_URL — a developer running only `make dev-db` still gets a green run,
// CI provides the service (ci.yml).
func mailpitBase() string {
	if v := os.Getenv("MAILPIT_URL"); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "http://127.0.0.1:8025"
}

// smtpAddr is the address the env's SMTP notifier dials.
func smtpAddr() string {
	if v := os.Getenv("SMTP_ADDR"); v != "" {
		return v
	}
	return "127.0.0.1:1025"
}

// requireMailpit skips the test when the catcher is not running.
func requireMailpit(t *testing.T) {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(mailpitBase() + "/api/v1/info")
	if err != nil {
		t.Skipf("Mailpit unreachable at %s (%v); skipping the round-trip proof", mailpitBase(), err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Skipf("Mailpit /api/v1/info = %d; skipping", resp.StatusCode)
	}
}

// mailpitCode polls the catcher for the newest message to addr and returns the
// recovery code from its text body.
func mailpitCode(t *testing.T, addr string) string {
	t.Helper()
	text := mailpitText(t, addr)
	m := recoveryCodeRE.FindStringSubmatch(text)
	require.Len(t, m, 2, "the mail body carries no recovery code:\n%s", text)
	return m[1]
}

// mailpitText polls the catcher for the newest message to addr and returns its
// text body (032ec B4 needs the body of a mail that carries no recovery link).
func mailpitText(t *testing.T, addr string) string {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second}
	type recipient struct {
		Address string `json:"Address"`
	}
	type message struct {
		ID string `json:"ID"`
		To []recipient
	}
	var found message
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(mailpitBase() + "/api/v1/messages")
		require.NoError(t, err, "mailpit messages")
		var list struct {
			Messages []message `json:"messages"`
		}
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&list), "decode messages")
		_ = resp.Body.Close()
		for _, m := range list.Messages {
			for _, to := range m.To {
				if strings.EqualFold(to.Address, addr) {
					found = m
				}
			}
		}
		if found.ID != "" {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	require.NotEmpty(t, found.ID, "no message reached Mailpit for %s", addr)

	resp, err := client.Get(mailpitBase() + "/api/v1/message/" + found.ID)
	require.NoError(t, err, "mailpit message")
	defer func() { _ = resp.Body.Close() }()
	var body struct {
		Text string `json:"Text"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body), "decode message")
	return body.Text
}

var recoveryCodeRE = regexp.MustCompile(`recover/confirm\?code=([A-Z0-9]{4}-[A-Z0-9]{4})`)

// recoveryEnv is the production-posture env with the SMTP notifier wired.
func recoveryEnv(t *testing.T) *oidcEnv {
	t.Helper()
	return newOIDCEnvOpts(t, oidcEnvOpts{
		wireConfig: true, loginStub: false, admin: true,
		notifier: "smtp", smtpAddr: smtpAddr(),
	})
}

// a11 posts the recovery form the way the browser does (D6 same-origin).
func (e *oidcEnv) a11(email string) *httptest.ResponseRecorder {
	return e.do(http.MethodPost, "/t/"+e.slug+"/recover", e.browser(), url.Values{"email": {email}})
}

// a12 posts the new password with the code.
func (e *oidcEnv) a12(code, password string) *httptest.ResponseRecorder {
	return e.do(http.MethodPost, "/t/"+e.slug+"/recover/confirm", e.browser(), url.Values{
		"code": {code}, "password": {password}, "confirm": {password},
	})
}

// verifies reports whether the address + password pair authenticates through
// the directory's real credential verifier.
func (e *oidcEnv) verifies(t *testing.T, addr, password string) bool {
	t.Helper()
	_, err := directory.NewCredentialVerifier(e.tenantPool).
		VerifyPassword(context.Background(), e.tenantID, addr, password)
	return err == nil
}

// liveCodes counts the subject's claimable recovery rows.
func (e *oidcEnv) liveCodes(t *testing.T, subject string) int {
	t.Helper()
	return e.countAuthn(t, `SELECT count(*) FROM authn.recovery_codes
		WHERE tenant_id = $1 AND user_id = $2 AND used_at IS NULL`, e.tenantID, subject)
}

// --- I4 ---------------------------------------------------------------------

// I4 — the `A-recovery` round-trip (spec.md §5.1): A11 → a real message in
// Mailpit → A12 with the mailed code → the password changes → the OLD password
// no longer verifies and the new one does.
func TestRecoveryRoundTripThroughMailpit(t *testing.T) {
	requireMailpit(t)
	e := recoveryEnv(t)
	email := "i4-" + uuid.NewString()[:8] + "@example.com"
	_, subject := e.registerAccount(t, email, "I Four", "password", itStrongPassword)
	require.True(t, e.verifies(t, email, itStrongPassword), "fixture password must verify")

	rec := e.a11(email)
	require.Equal(t, http.StatusOK, rec.Code, "A11: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), "If an account exists for that email")

	code := mailpitCode(t, email)

	rec = e.a12(code, itNewPassword)
	require.Equal(t, http.StatusOK, rec.Code, "A12: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), "Password updated")

	require.True(t, e.verifies(t, email, itNewPassword), "the new password must verify")
	require.False(t, e.verifies(t, email, itStrongPassword), "the old password must stop verifying")

	require.Equal(t, 1, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.recovery.reset' AND subject = $2`,
		e.tenantID, "user/"+subject))
	// Metadata-only: the audit row never carries the address or the code.
	require.Equal(t, 0, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action LIKE 'authn.recovery.%' AND subject = $2
		    AND (payload::text LIKE '%' || $3 || '%' OR payload::text LIKE '%' || $4 || '%')`,
		e.tenantID, "user/"+subject, email, code), "an audit payload leaks the address or the code")

	// I5: the same code cannot be replayed.
	rec = e.a12(code, "another-correct-horse-battery")
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "replay: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), "This link has expired or was already used")
	require.True(t, e.verifies(t, email, itNewPassword), "a replay must not change the password")
}

// itNewPassword satisfies the tenant policy and differs from the fixture.
const itNewPassword = "a-different-correct-horse-battery"

// --- I6 ---------------------------------------------------------------------

// I6 — a password the DIRECTORY rejects is not a one-shot burn: the claim is
// released, so the same code works on the retry (the two-phase proof).
func TestRecoveryPolicyRejectionKeepsTheCodeLive(t *testing.T) {
	requireMailpit(t)
	e := recoveryEnv(t)
	email := "i6-" + uuid.NewString()[:8] + "@example.com"
	_, subject := e.registerAccount(t, email, "I Six", "password", itStrongPassword)

	require.Equal(t, http.StatusOK, e.a11(email).Code)
	code := mailpitCode(t, email)

	// 70 characters: past the default max_length 64, so the handler's own floor
	// passes and the directory is the authority that rejects it.
	tooLong := strings.Repeat("a", 70)
	rec := e.a12(code, tooLong)
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "policy rejection: %s", rec.Body.String())

	require.Equal(t, 1, e.liveCodes(t, subject), "the code must stay claimable after a policy rejection")
	require.Equal(t, 1, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.recovery.reset_abandoned' AND subject = $2`,
		e.tenantID, "user/"+subject))
	require.True(t, e.verifies(t, email, itStrongPassword), "the fixture password must be untouched")

	// The same code now succeeds — the release really restored it.
	require.Equal(t, http.StatusOK, e.a12(code, itNewPassword).Code)
	require.True(t, e.verifies(t, email, itNewPassword))
}

// --- I8 ---------------------------------------------------------------------

// I8 — the post-reset containment: the done page's envelope authorises exactly
// one subject-wide revoke, which ends that subject's sessions.
func TestRecoveryRevokeEndsSessions(t *testing.T) {
	requireMailpit(t)
	e := recoveryEnv(t)
	email := "i8-" + uuid.NewString()[:8] + "@example.com"
	_, subject := e.registerAccount(t, email, "I Eight", "password", itStrongPassword)

	require.Equal(t, http.StatusOK, e.a11(email).Code)
	done := e.a12(mailpitCode(t, email), itNewPassword)
	require.Equal(t, http.StatusOK, done.Code)

	token := revokeTokenRE.FindStringSubmatch(done.Body.String())
	require.Len(t, token, 2, "the done page carries no revoke envelope:\n%s", done.Body.String())

	before := e.countAuthn(t,
		`SELECT count(*) FROM authn.sessions WHERE tenant_id = $1 AND subject = $2 AND ended_at IS NULL`,
		e.tenantID, subject)
	require.GreaterOrEqual(t, before, 1, "A6 established a session to contain")

	rec := e.do(http.MethodPost, "/t/"+e.slug+"/recover/revoke", e.browser(), url.Values{
		"subject": {subject}, "token": {token[1]},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code, "revoke: %s", rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "/login?recovered=1")
	require.Equal(t, 0, e.countAuthn(t,
		`SELECT count(*) FROM authn.sessions WHERE tenant_id = $1 AND subject = $2 AND ended_at IS NULL`,
		e.tenantID, subject), "every session for the subject must be ended")
	require.Equal(t, 1, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.recovery.revoked_all' AND subject = $2`,
		e.tenantID, "user/"+subject))

	// The envelope is action-bound, not nonce-consumed (E15/A): the action is
	// idempotent, so a replay inside the TTL is harmless and still ends nothing.
	replay := e.do(http.MethodPost, "/t/"+e.slug+"/recover/revoke", e.browser(), url.Values{
		"subject": {subject}, "token": {token[1]},
	})
	require.Equal(t, http.StatusSeeOther, replay.Code, "a replay is idempotent, not an error")
	require.Equal(t, 0, e.countAuthn(t,
		`SELECT count(*) FROM authn.sessions WHERE tenant_id = $1 AND subject = $2 AND ended_at IS NULL`,
		e.tenantID, subject))

	// The info string binds the envelope to exactly this subject: the same token
	// aimed at another subject is refused and revokes nothing.
	wrong := e.do(http.MethodPost, "/t/"+e.slug+"/recover/revoke", e.browser(), url.Values{
		"subject": {"someone-else"}, "token": {token[1]},
	})
	require.Equal(t, http.StatusForbidden, wrong.Code, "the envelope must not authorise another subject")
}

var revokeTokenRE = regexp.MustCompile(`name="token" value="([^"]+)"`)

// --- I11 --------------------------------------------------------------------

// I11 — with the default log sink the address is never printed and the code is
// never printed: the log line carries a fingerprint only (D-E8/E11).
func TestRecoveryLogSinkLeaksNothing(t *testing.T) {
	var logs bytes.Buffer
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false, admin: true, logOut: &logs})
	email := "i11-" + uuid.NewString()[:8] + "@example.com"
	e.registerAccount(t, email, "I Eleven", "password", itStrongPassword)

	before := logs.Len()
	require.Equal(t, http.StatusOK, e.a11(email).Code)
	written := logs.String()[before:]

	require.Contains(t, written, "recipient_fp", "the log sink must record a fingerprint")
	require.NotContains(t, written, email, "the log sink must never print the address")
	require.NotContains(t, written, "recover/confirm", "the log sink must never print the link")
}

// --- I12 --------------------------------------------------------------------

// I12 — the request throttle bounds A11 per tenant‖address and answers the
// exact copy without a retry count.
func TestRecoveryRequestThrottle(t *testing.T) {
	requireMailpit(t)
	e := recoveryEnv(t)
	email := "i12-" + uuid.NewString()[:8] + "@example.com"
	e.registerAccount(t, email, "I Twelve", "password", itStrongPassword)

	for i := 0; i < 10; i++ {
		rec := e.a11(email)
		require.Equal(t, http.StatusOK, rec.Code, "attempt %d: %s", i+1, rec.Body.String())
	}
	rec := e.a11(email)
	require.Equal(t, http.StatusTooManyRequests, rec.Code, "the 11th attempt must be throttled")
	require.Contains(t, rec.Body.String(), "Too many attempts")

	// 034b §4 I4 (F7): the throttle writes authn.recovery.rate_limited with the
	// SH-D4 explicit outcome override and a recipient FINGERPRINT — never the
	// address (audit-only; no fact row on this path).
	require.Equal(t, 1, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.recovery.rate_limited'
		    AND payload->>'outcome' = 'failure'
		    AND payload ? 'recipient_fp'`,
		e.tenantID), "the throttle must write its outcome-override row")
	require.Zero(t, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.recovery.rate_limited'
		    AND payload::text LIKE '%'||$2||'%'`,
		e.tenantID, email), "the rate_limited row must never carry the address")
}

// --- I13 --------------------------------------------------------------------

// I13 — the confirm throttle bounds A12 per tenant‖client and answers with the
// SAME invalid-code state, so a throttle cannot be told apart from a dead code.
func TestRecoveryConfirmThrottleLooksInvalid(t *testing.T) {
	e := recoveryEnv(t)
	started := time.Now().Add(-time.Second)

	var bodies []string
	for i := 0; i < 11; i++ {
		rec := e.a12("AAAA-BBBB", itNewPassword)
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "attempt %d: %s", i+1, rec.Body.String())
		require.Contains(t, rec.Body.String(), "This link has expired or was already used")
		bodies = append(bodies, oracleNonceRE.ReplaceAllString(rec.Body.String(), `nonce="X"`))
	}
	for i := 1; i < len(bodies); i++ {
		require.Equal(t, bodies[0], bodies[i], "the throttle must be indistinguishable from an invalid code")
	}
	// Ten attempts reached the engine; the eleventh never did.
	require.Equal(t, 10, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.recovery.code_rejected' AND occurred_at > $2`,
		e.tenantID, started), "the throttled attempt must not reach the engine")
}

// --- I14 --------------------------------------------------------------------

// I14 — an unreachable SMTP relay never changes the A11 response: the code is
// still committed, so the user can retry once the relay is back.
func TestRecoveryTransportFailureIsUniform(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{
		wireConfig: true, loginStub: false, admin: true,
		notifier: "smtp", smtpAddr: "127.0.0.1:1",
	})
	email := "i14-" + uuid.NewString()[:8] + "@example.com"
	_, subject := e.registerAccount(t, email, "I Fourteen", "password", itStrongPassword)

	rec := e.a11(email)
	require.Equal(t, http.StatusOK, rec.Code, "a dead relay must not fail the request")
	require.Contains(t, rec.Body.String(), "If an account exists for that email")
	require.Equal(t, 1, e.liveCodes(t, subject), "the code must survive the send failure")
}

// --- I15 --------------------------------------------------------------------

// I15 — a passkey-only subject (no credentials row) can recover: A12 CREATES
// the password, so recovery is offered to every subject (§9 Q2 A, part 1).
func TestRecoveryCreatesPasswordForPasskeyOnlySubject(t *testing.T) {
	requireMailpit(t)
	e := recoveryEnv(t)
	email := "i15-" + uuid.NewString()[:8] + "@example.com"

	rec := e.postJSON("/admin/v1/users", `{"email":"`+email+`","name":"I Fifteen"}`)
	require.Equal(t, http.StatusCreated, rec.Code, "fixture user: %s", rec.Body.String())
	subject := e.subjectOf(t, email)
	require.Equal(t, 0, e.countAuthn(t,
		`SELECT count(*) FROM directory.credentials WHERE tenant_id = $1 AND user_id = $2`,
		e.tenantID, subject), "the fixture must start with no password")

	require.Equal(t, http.StatusOK, e.a11(email).Code)
	rec = e.a12(mailpitCode(t, email), itNewPassword)
	require.Equal(t, http.StatusOK, rec.Code, "A12: %s", rec.Body.String())

	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM directory.credentials WHERE tenant_id = $1 AND user_id = $2`,
		e.tenantID, subject), "recovery must create the credential row")
	require.True(t, e.verifies(t, email, itNewPassword))
}

// --- I16 --------------------------------------------------------------------

// I16 — an identifier that is still verified = false can still recover (§9 Q2 A,
// part 2): the gate is the identifier's existence, not its verification state.
func TestRecoveryOfferedToUnverifiedIdentifier(t *testing.T) {
	requireMailpit(t)
	e := recoveryEnv(t)
	email := "i16-" + uuid.NewString()[:8] + "@example.com"
	_, subject := e.registerAccount(t, email, "I Sixteen", "password", itStrongPassword)
	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM directory.identifiers
		  WHERE tenant_id = $1 AND normalized_value = $2 AND verified = false`,
		e.tenantID, email), "the A6 identifier must be unverified for this proof")

	require.Equal(t, http.StatusOK, e.a11(email).Code)
	require.Equal(t, 1, e.liveCodes(t, subject), "an unverified address must still receive a code")
}

// --- I3 ---------------------------------------------------------------------

// I3 — an unknown address writes nothing: the row count IS the proof that the
// engine never minted a code for a stranger.
func TestRecoveryUnknownAddressWritesNothing(t *testing.T) {
	e := recoveryEnv(t)
	before := e.countAuthn(t, `SELECT count(*) FROM authn.recovery_codes WHERE tenant_id = $1`, e.tenantID)

	rec := e.a11("nobody-" + uuid.NewString()[:8] + "@example.com")
	require.Equal(t, http.StatusOK, rec.Code, "an unknown address is a uniform 200")
	require.Contains(t, rec.Body.String(), "If an account exists for that email")

	require.Equal(t, before, e.countAuthn(t,
		`SELECT count(*) FROM authn.recovery_codes WHERE tenant_id = $1`, e.tenantID),
		"an unknown address must write no code")
}
