//go:build integration

// 033 §6 integration proofs for the session cookie, the account surface gate
// and the step-up/logout hardening. Everything runs over the real composition
// (gateway → mount → Flows → session.Store → Postgres) the way a browser drives
// it: PRG after every POST and Origin on every state-changing request.
package main

import (
	"bytes"
	"context"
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

// signInOpts tunes signInLanding.
type signInOpts struct {
	remember string // A2 body remember=1 (D9 — persisted on the auth request)
	cookie   string // extra Cookie header on the A2 POST (remember-device, I14)
}

// signInLanding drives A1 → A2 and returns the post-A2 landing path plus the
// live auth request id. The landing is /consent for a plain password login,
// /mfa when the tenant requires a second factor and the subject is enrolled,
// /register/mfa when it is required but the subject is not enrolled.
func signInLanding(t *testing.T, e *oidcEnv, o signInOpts) (landing, reqID string) {
	t.Helper()
	loginURL := startFlow(t, e, nil)
	reqID = loginURL.Query().Get("authRequestID")
	require.NotEmpty(t, reqID, "no authRequestID in %q", loginURL)

	target := loginURL.RequestURI()
	rec := e.do(http.MethodGet, target, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code, "A1 status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `name="identifier"`)

	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"continue"}, "identifier": {e.loginIdentifier},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code,
		"A1 continue status=%d body=%s", rec.Code, rec.Body.String())
	target = pathOf(t, rec.Header().Get("Location"))

	form := url.Values{"authRequestID": {reqID}, "action": {"verify"}, "password": {e.loginPassword}}
	if o.remember != "" {
		form.Set("remember", o.remember)
	}
	hdr := e.browser()
	if o.cookie != "" {
		hdr["Cookie"] = o.cookie
	}
	rec = e.do(http.MethodPost, target, hdr, form)
	require.Equal(t, http.StatusSeeOther, rec.Code, "A2 status=%d body=%s", rec.Code, rec.Body.String())
	return pathOf(t, rec.Header().Get("Location")), reqID
}

// allowConsent GETs A5 and posts allow; the returned recorder is the finalize
// response — the completion site that carries the session cookie (D21).
func allowConsent(t *testing.T, e *oidcEnv, reqID string) *httptest.ResponseRecorder {
	t.Helper()
	target := "/t/" + e.slug + "/consent?authRequestID=" + reqID
	rec := e.do(http.MethodGet, target, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code, "consent GET status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "Allow")
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"allow"},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code,
		"consent allow status=%d body=%s", rec.Code, rec.Body.String())
	return rec
}

// driveSignIn is signInLanding + A5 allow for a plain password login and
// returns the finalize recorder (its Set-Cookie is the session cookie).
func driveSignIn(t *testing.T, e *oidcEnv, o signInOpts) (*httptest.ResponseRecorder, string) {
	t.Helper()
	landing, reqID := signInLanding(t, e, o)
	require.Contains(t, landing, "/consent", "expected a consent landing, got %s", landing)
	return allowConsent(t, e, reqID), reqID
}

// cookieNamed returns the Set-Cookie entry with that name, or nil.
func cookieNamed(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// sessionCookieHeader is the request Cookie header for a session id.
func sessionCookieHeader(id string) map[string]string {
	return map[string]string{"Cookie": "asmita_session=" + id}
}

// insertSession writes a session row directly so the negative matrix can build
// ended / idle-expired states without driving three extra sign-ins.
func insertSession(t *testing.T, e *oidcEnv, subject string, idle, absolute time.Duration, active bool) string {
	t.Helper()
	id := "sess-" + uuid.NewString()
	now := time.Now().UTC()
	var endedAt, endReason any
	if !active {
		endedAt, endReason = now, "logout"
	}
	_, err := e.sys.Exec(context.Background(), `
INSERT INTO authn.sessions
  (tenant_id, region, id, subject, client_id, active, authenticated_at, issued_at, last_active_at,
   idle_expires_at, expires_at, aal, acr, amr, auth_method, remember_me, ended_at, end_reason, version)
VALUES ($1,$2,$3,$4,$5,$6,$7,$7,$7,$8,$9,1,'urn:asmita:aal1','{pwd}','pwd',false,$10,$11,0)`,
		e.tenantID, e.region, id, subject, webClientID, active, now,
		now.Add(idle), now.Add(absolute), endedAt, endReason)
	require.NoError(t, err, "insert session")
	return id
}

// I2 (033 §6.2): the cookie is minted at OIDC finalize with the D2 attributes;
// unchecked = browser-session (no Max-Age), remember=1 = absolute TTL and the
// flag persisted on the auth request.
func TestSessionCookieAtFinalize(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})

	// Unchecked: a browser-session cookie.
	rec, reqID := driveSignIn(t, e, signInOpts{})
	c := cookieNamed(rec.Result().Cookies(), "asmita_session")
	require.NotNil(t, c, "no asmita_session in %v", rec.Header().Values("Set-Cookie"))
	require.True(t, c.HttpOnly, "cookie must be HttpOnly")
	require.Equal(t, http.SameSiteLaxMode, c.SameSite, "cookie must be SameSite=Lax")
	require.True(t, c.Secure, "cookie must be Secure (Insecure is false in this env): %v",
		rec.Header().Values("Set-Cookie"))
	require.Equal(t, "/t/"+e.slug, c.Path, "cookie path must be the issuer prefix")
	require.Zero(t, c.MaxAge, "unchecked ⇒ browser-session cookie")
	require.NotContains(t, strings.Join(rec.Header().Values("Set-Cookie"), "\n"), "Max-Age",
		"unchecked ⇒ no Max-Age on the wire")
	require.Equal(t, 0, e.countAuthn(t, `
SELECT count(*) FROM authn.auth_requests WHERE tenant_id=$1 AND id=$2 AND remember_session`,
		e.tenantID, reqID), "remember_session must stay false")

	// Checked: Max-Age ≈ the absolute TTL and the flag persisted.
	rec, reqID = driveSignIn(t, e, signInOpts{remember: "1"})
	c = cookieNamed(rec.Result().Cookies(), "asmita_session")
	require.NotNil(t, c)
	require.Positive(t, c.MaxAge, "remember=1 ⇒ Max-Age on the cookie")
	var expires time.Time
	require.NoError(t, e.sys.QueryRow(context.Background(), `
SELECT expires_at FROM authn.sessions WHERE tenant_id=$1 AND id=$2`,
		e.tenantID, c.Value).Scan(&expires), "read session expiry")
	require.InDelta(t, time.Until(expires).Seconds(), float64(c.MaxAge), 5,
		"Max-Age must be the remaining absolute TTL")
	require.Equal(t, 1, e.countAuthn(t, `
SELECT count(*) FROM authn.auth_requests WHERE tenant_id=$1 AND id=$2 AND remember_session`,
		e.tenantID, reqID), "remember_session must be true after finalize")
}

// I3 (033 §6.2): the resolver positive — I2's cookie renders the account
// landing in the account shell.
func TestAccountSurfaceWithSessionCookie(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	rec, _ := driveSignIn(t, e, signInOpts{})
	c := cookieNamed(rec.Result().Cookies(), "asmita_session")
	require.NotNil(t, c)

	acct := e.do(http.MethodGet, "/t/"+e.slug+"/account", sessionCookieHeader(c.Value), nil)
	require.Equal(t, http.StatusOK, acct.Code, "account status=%d body=%s", acct.Code, acct.Body.String())
	require.Contains(t, acct.Body.String(), "<h1>Your account</h1>")
	require.Contains(t, acct.Body.String(), "a-shell--account")
}

// I4 (033 §6.2): the resolver negative matrix — every unauthenticated shape is
// a 302 to the D22 error page, and none of them logs a store fault.
func TestAccountResolverNegativeMatrix(t *testing.T) {
	var logs bytes.Buffer
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false, logOut: &logs})

	account := func(cookie string) *httptest.ResponseRecorder {
		hdr := map[string]string{}
		if cookie != "" {
			hdr["Cookie"] = cookie
		}
		return e.do(http.MethodGet, "/t/"+e.slug+"/account", hdr, nil)
	}

	// No cookie.
	rec := account("")
	require.Equal(t, http.StatusFound, rec.Code, "no cookie status=%d", rec.Code)
	require.Contains(t, rec.Header().Get("Location"), "/error")

	// Garbage value (never a store error).
	rec = account("asmita_session=not-a-session")
	require.Equal(t, http.StatusFound, rec.Code, "garbage status=%d body=%s", rec.Code, rec.Body.String())

	// Ended session.
	ended := insertSession(t, e, "subject-ended", 12*time.Hour, 30*24*time.Hour, false)
	rec = account("asmita_session=" + ended)
	require.Equal(t, http.StatusFound, rec.Code, "ended status=%d body=%s", rec.Code, rec.Body.String())

	// Idle-expired session (active, but the idle window is in the past).
	idle := insertSession(t, e, "subject-idle", -time.Hour, 30*24*time.Hour, true)
	rec = account("asmita_session=" + idle)
	require.Equal(t, http.StatusFound, rec.Code, "idle status=%d body=%s", rec.Code, rec.Body.String())

	// A live session from another tenant has no row on this path.
	other := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	mine := insertSession(t, e, "subject-cross", 12*time.Hour, 30*24*time.Hour, true)
	rec = other.do(http.MethodGet, "/t/"+other.slug+"/account", sessionCookieHeader(mine), nil)
	require.Equal(t, http.StatusFound, rec.Code, "cross-tenant status=%d body=%s", rec.Code, rec.Body.String())

	require.NotContains(t, logs.String(), "session resolve failed",
		"an absent/invalid session is not a store fault: %s", logs.String())
	require.NotContains(t, logs.String(), "level=ERROR",
		"the negative matrix must not log errors: %s", logs.String())
	require.NotContains(t, logs.String(), `"level":"ERROR"`,
		"the negative matrix must not log errors (JSON sink): %s", logs.String())
}

// I10 (033 §6.2): reauth hardening — method, origin, target validation all run
// before the limiter; the 11th verify attempt in the window is refused.
func TestReauthHardening(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	rec, _ := driveSignIn(t, e, signInOpts{})
	c := cookieNamed(rec.Result().Cookies(), "asmita_session")
	require.NotNil(t, c)
	cookie := sessionCookieHeader(c.Value)
	reauth := "/t/" + e.slug + "/reauth"
	body := url.Values{"action": {"totp_disable"}, "resume": {"/account"}, "password": {"wrong-password"}}

	// GET ⇒ 405.
	r := e.do(http.MethodGet, reauth, cookie, nil)
	require.Equal(t, http.StatusMethodNotAllowed, r.Code, "GET status=%d", r.Code)

	// Cross-origin ⇒ 403 (D6), before any session work.
	r = e.do(http.MethodPost, reauth, map[string]string{"Origin": "https://evil.test"}, body)
	require.Equal(t, http.StatusForbidden, r.Code, "cross-origin status=%d", r.Code)

	// No session ⇒ 302 to the D22 error page (origin is fine).
	r = e.do(http.MethodPost, reauth, e.browser(), body)
	require.Equal(t, http.StatusFound, r.Code, "no-session status=%d", r.Code)
	require.Contains(t, r.Header().Get("Location"), "error=login_required")

	// Unvalidated targets ⇒ 404 BEFORE the limiter is charged.
	r = e.do(http.MethodPost, reauth, withOrigin(cookie), url.Values{
		"action": {"totp_disable"}, "resume": {"https://evil.test"}, "password": {"x"},
	})
	require.Equal(t, http.StatusNotFound, r.Code, "resume=https status=%d", r.Code)
	r = e.do(http.MethodPost, reauth, withOrigin(cookie), url.Values{
		"action": {"evil_action"}, "resume": {"/account"}, "password": {"x"},
	})
	require.Equal(t, http.StatusNotFound, r.Code, "unknown action status=%d", r.Code)
	for i := 0; i < 12; i++ {
		r = e.do(http.MethodPost, reauth, withOrigin(cookie), url.Values{
			"action": {"evil_action"}, "resume": {"/account"}, "password": {"x"},
		})
		require.Equal(t, http.StatusNotFound, r.Code,
			"attempt %d: pre-limiter 404 expected, got %d", i+1, r.Code)
	}

	// 10 wrong passwords are allowed (303 back with the generic failure).
	for i := 0; i < 10; i++ {
		r = e.do(http.MethodPost, reauth, withOrigin(cookie), body)
		require.Equal(t, http.StatusSeeOther, r.Code,
			"attempt %d: status=%d body=%s", i+1, r.Code, r.Body.String())
		require.Contains(t, r.Header().Get("Location"), "stepup=totp_disable")
		require.Contains(t, r.Header().Get("Location"), "reauth_error=1")
	}
	// The 11th is refused.
	r = e.do(http.MethodPost, reauth, withOrigin(cookie), body)
	require.Equal(t, http.StatusTooManyRequests, r.Code,
		"11th attempt status=%d body=%s", r.Code, r.Body.String())
	require.NotEmpty(t, r.Header().Get("Retry-After"), "429 must carry Retry-After")
}

// I15 (033 §6.2): logout — confirm render, ended row + audit, both cookie names
// expired, signed-out state, and an idempotent cookie-independent repeat.
func TestLogoutEndsSessionAndSweepsCookies(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	rec, _ := driveSignIn(t, e, signInOpts{})
	c := cookieNamed(rec.Result().Cookies(), "asmita_session")
	require.NotNil(t, c)
	cookie := sessionCookieHeader(c.Value)
	logout := "/t/" + e.slug + "/logout"

	// GET with a live session ⇒ the confirm page.
	r := e.do(http.MethodGet, logout, cookie, nil)
	require.Equal(t, http.StatusOK, r.Code, "confirm status=%d body=%s", r.Code, r.Body.String())
	require.Contains(t, r.Body.String(), "<h1>Sign out?</h1>")
	require.Contains(t, r.Body.String(), "You&#39;re signed in on 1 device.")

	// GET without a session ⇒ the signed-out state directly.
	r = e.do(http.MethodGet, logout, nil, nil)
	require.Equal(t, http.StatusOK, r.Code, "signed-out status=%d body=%s", r.Code, r.Body.String())
	require.Contains(t, r.Body.String(), "You have been signed out.")

	// POST ⇒ end + sweep + PRG.
	r = e.do(http.MethodPost, logout, withOrigin(cookie), url.Values{})
	require.Equal(t, http.StatusSeeOther, r.Code, "POST status=%d body=%s", r.Code, r.Body.String())
	require.Contains(t, r.Header().Get("Location"), "state=signed_out")

	var active bool
	var reason *string
	require.NoError(t, e.sys.QueryRow(context.Background(), `
SELECT active, end_reason FROM authn.sessions WHERE tenant_id=$1 AND id=$2`,
		e.tenantID, c.Value).Scan(&active, &reason))
	require.False(t, active, "session must be ended")
	require.NotNil(t, reason)
	require.Equal(t, "logout", *reason)

	require.Equal(t, 1, e.countAudit(t, `
SELECT count(*) FROM audit.audit_log WHERE tenant_id=$1 AND action='authn.session.ended'`,
		e.tenantID), "authn.session.ended must be recorded once")

	// Both cookie name variants are expired (CVE-2025-12390).
	swept := r.Result().Cookies()
	for _, name := range []string{"asmita_session", "__Host-asmita_session"} {
		got := cookieNamed(swept, name)
		require.NotNil(t, got, "logout must sweep %s, got %v", name, swept)
		require.Negative(t, got.MaxAge, "%s must be expired", name)
	}

	// The state renders, and a repeat POST without any cookie is identical.
	r2 := e.do(http.MethodGet, pathOf(t, r.Header().Get("Location")), nil, nil)
	require.Equal(t, http.StatusOK, r2.Code, "state status=%d body=%s", r2.Code, r2.Body.String())
	require.Contains(t, r2.Body.String(), "You have been signed out.")

	r3 := e.do(http.MethodPost, logout, e.browser(), url.Values{})
	require.Equal(t, http.StatusSeeOther, r3.Code, "repeat POST status=%d", r3.Code)
	require.Equal(t, r.Header().Get("Location"), r3.Header().Get("Location"),
		"repeat POST must land on the same state (idempotent)")
	require.Equal(t, 1, e.countAudit(t, `
SELECT count(*) FROM audit.audit_log WHERE tenant_id=$1 AND action='authn.session.ended'`,
		e.tenantID), "a cookie-less repeat must not write a second ended row")
}

var anchorHrefRe = regexp.MustCompile(`<a[^>]+href="([^"]+)"`)

// I16 (033 §6.2): every link the account shell renders resolves — the dead-link
// regression test for D11.
func TestAccountShellNavResolves(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	rec, _ := driveSignIn(t, e, signInOpts{})
	c := cookieNamed(rec.Result().Cookies(), "asmita_session")
	require.NotNil(t, c)
	cookie := sessionCookieHeader(c.Value)

	acct := e.do(http.MethodGet, "/t/"+e.slug+"/account", cookie, nil)
	require.Equal(t, http.StatusOK, acct.Code, "account status=%d body=%s", acct.Code, acct.Body.String())

	matches := anchorHrefRe.FindAllStringSubmatch(acct.Body.String(), -1)
	require.NotEmpty(t, matches, "no anchors rendered in the account shell")
	seen := map[string]bool{}
	for _, m := range matches {
		href := strings.ReplaceAll(m[1], "&amp;", "&")
		if strings.HasPrefix(href, "#") || seen[href] {
			continue
		}
		seen[href] = true
		require.True(t, strings.HasPrefix(href, "/t/"+e.slug),
			"account link %q must stay inside the tenant prefix", href)
		r := e.do(http.MethodGet, href, cookie, nil)
		require.Equal(t, http.StatusOK, r.Code, "link %q status=%d body=%s", href, r.Code, r.Body.String())
	}
	for _, want := range []string{
		"/t/" + e.slug + "/account",
		"/t/" + e.slug + "/account/authenticator",
		"/t/" + e.slug + "/account/backup-codes",
		"/t/" + e.slug + "/logout",
	} {
		require.True(t, seen[want], "the shipped nav must link %q (got %v)", want, seen)
	}
}

// I17 (033 §6.2): the CSRF sweep over every new POST route — a missing or
// foreign Origin is 403, the same origin is not.
func TestAccountPostRoutesRejectForeignOrigin(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	rec, _ := driveSignIn(t, e, signInOpts{})
	c := cookieNamed(rec.Result().Cookies(), "asmita_session")
	require.NotNil(t, c)
	cookie := sessionCookieHeader(c.Value)

	type route struct {
		path string
		form url.Values
	}
	routes := []route{
		{"/t/" + e.slug + "/account/authenticator",
			url.Values{"action": {"verify"}, "code": {"000000"}}},
		{"/t/" + e.slug + "/account/backup-codes",
			url.Values{"action": {"done"}}},
		{"/t/" + e.slug + "/reauth",
			url.Values{"action": {"totp_disable"}, "resume": {"/account"}, "password": {"x"}}},
		{"/t/" + e.slug + "/logout", url.Values{}},
	}
	for _, rt := range routes {
		// Missing Origin ⇒ 403.
		hdr := map[string]string{"Cookie": cookie["Cookie"]}
		r := e.do(http.MethodPost, rt.path, hdr, rt.form)
		require.Equal(t, http.StatusForbidden, r.Code, "%s: missing Origin status=%d", rt.path, r.Code)
		// Foreign Origin ⇒ 403.
		hdr["Origin"] = "https://evil.test"
		r = e.do(http.MethodPost, rt.path, hdr, rt.form)
		require.Equal(t, http.StatusForbidden, r.Code, "%s: foreign Origin status=%d", rt.path, r.Code)
	}
	// Same origin is not blocked (statuses differ per route by design).
	for _, rt := range routes {
		r := e.do(http.MethodPost, rt.path, map[string]string{
			"Cookie": cookie["Cookie"], "Origin": "https://id.test",
		}, rt.form)
		require.NotEqual(t, http.StatusForbidden, r.Code,
			"%s: same-origin must pass the origin gate, got 403", rt.path)
	}
}
