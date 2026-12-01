//go:build integration

package main

// §6.2 integration proofs for 032c (sign-in step machine). Everything here
// drives the REAL composition — gateway router → mount → Flows → opstorage →
// Postgres — over the httptest recorder the OIDC env already provides. The
// login stub is unset for every production-posture proof (I1): D4's mount gate
// must dispatch /login to Flows whenever Flows is non-nil.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// startFlow kicks off the authorization-code flow and returns the login URL
// the engine redirects the browser to (carrying a live authRequestID). extra
// is merged into the authorize query (prompt, etc.).
func startFlow(t *testing.T, e *oidcEnv, extra url.Values) *url.URL {
	t.Helper()
	disc := e.discover(t)
	q := url.Values{
		"client_id":             {webClientID},
		"redirect_uri":          {authnRedirect},
		"response_type":         {"code"},
		"scope":                 {"openid profile email"},
		"state":                 {"st-flow"},
		"nonce":                 {"n-flow"},
		"code_challenge":        {s256("flow-verifier")},
		"code_challenge_method": {"S256"},
	}
	for k, vs := range extra {
		q[k] = vs
	}
	rec := e.do(http.MethodGet, pathOf(t, disc.AuthorizationEndpoint)+"?"+q.Encode(), nil, nil)
	require.Equal(t, http.StatusFound, rec.Code, "authorize status=%d body=%s", rec.Code, rec.Body.String())
	loc, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	require.Contains(t, loc.Path, "/t/"+e.slug+"/login")
	return loc
}

// I1 — with the login stub NOT mounted, GET /login answers the A1 page: the
// D4 mount gate dispatches on Flows, not on the stub.
func TestSignInMountGateFlowsWithoutStub(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	loginURL := startFlow(t, e, nil)

	rec := e.do(http.MethodGet, loginURL.RequestURI(), nil, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `name="identifier"`)
	require.NotContains(t, rec.Body.String(), "not_implemented")
}

// I2 — with the stub mounted the same request still reaches Flows
// (behaviour-preserving for the conformance suite).
func TestSignInMountGateFlowsWithStubMounted(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: true})
	loginURL := startFlow(t, e, nil)

	rec := e.do(http.MethodGet, loginURL.RequestURI(), nil, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `name="identifier"`)
	require.NotContains(t, rec.Body.String(), "login_stub_ok")
}

// I3 — the §5.2 proof flow end to end: A1 → A2 → A5 → allow → code → token,
// with amr=["pwd"] and auth_time on the issued id_token.
func TestSignInRoundTripAmrAndAuthTime(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	disc := e.discover(t)
	verifier := randomVerifier(t)
	code := e.authorize(t, disc, webClientID, verifier)
	rec := e.do(http.MethodPost, pathOf(t, disc.TokenEndpoint), e.basic(webClientID), url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {authnRedirect},
		"code_verifier": {verifier},
	})
	require.Equal(t, http.StatusOK, rec.Code, "token status=%d body=%s", rec.Code, rec.Body.String())
	var tok struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tok))
	require.NotEmpty(t, tok.AccessToken)
	require.NotEmpty(t, tok.IDToken)

	parts := strings.Split(tok.IDToken, ".")
	require.Len(t, parts, 3)
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	var claims struct {
		AMR      []string `json:"amr"`
		ACR      string   `json:"acr"`
		AuthTime int64    `json:"auth_time"`
	}
	require.NoError(t, json.Unmarshal(payload, &claims))
	require.Equal(t, []string{"pwd"}, claims.AMR, "amr claims=%s", payload)
	require.NotZero(t, claims.AuthTime, "auth_time missing from %s", payload)

	// 034b §4 I5/I6 — password leg: the funnel hook fired exactly once with a
	// paired fact (one row per session creation), and the ACR pair value is
	// consistent across the id_token, the session row and the session.created
	// payload (Q-A9(a)).
	require.Equal(t, "urn:asmita:aal1", claims.ACR, "id_token.acr must be the unified pair value")
	require.Equal(t, 1, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.login.succeeded'`,
		e.tenantID), "exactly one funnel row for the session")
	require.Equal(t, 1, e.loginFactPair(t, "authn.v1.login.succeeded"),
		"the funnel fact must share its event_id with one audit row")
	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM authn.sessions WHERE tenant_id = $1`, e.tenantID))
	var sessACR string
	if err := e.sys.QueryRow(context.Background(),
		`SELECT acr FROM authn.sessions WHERE tenant_id = $1`,
		e.tenantID).Scan(&sessACR); err != nil {
		t.Fatalf("read session acr: %v", err)
	}
	require.Equal(t, "urn:asmita:aal1", sessACR, "session.acr must match the id_token")
	var createdACR string
	if err := e.sys.QueryRow(context.Background(),
		`SELECT payload->>'acr' FROM authn.outbox
		  WHERE tenant_id = $1 AND subject = 'authn.v1.session.created'`,
		e.tenantID).Scan(&createdACR); err != nil {
		t.Fatalf("read session.created acr: %v", err)
	}
	require.Equal(t, "urn:asmita:aal1", createdACR,
		"the session.created payload must carry the same pair value as the session")
}

// I4 — a grant remembered from the token exchange short-circuits A5: the
// second authorize run never renders the consent page.
func TestSignInGrantRemembersConsent(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	disc := e.discover(t)
	verifier := randomVerifier(t)
	code := e.authorize(t, disc, webClientID, verifier)
	rec := e.do(http.MethodPost, pathOf(t, disc.TokenEndpoint), e.basic(webClientID), url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {authnRedirect},
		"code_verifier": {verifier},
	})
	require.Equal(t, http.StatusOK, rec.Code)

	// Second run: drive A1 → A2 and assert the consent GET is a 303 to the
	// callback, never the A5 page.
	loginURL := startFlow(t, e, nil)
	reqID := loginURL.Query().Get("authRequestID")
	target := loginURL.RequestURI()
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"continue"}, "identifier": {e.loginIdentifier},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code)
	target = pathOf(t, rec.Header().Get("Location"))
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"verify"}, "password": {e.loginPassword},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code)
	target = pathOf(t, rec.Header().Get("Location"))
	rec = e.do(http.MethodGet, target, nil, nil)
	require.Equal(t, http.StatusSeeOther, rec.Code, "a remembered grant must skip A5, body=%s", rec.Body.String())
	require.NotContains(t, rec.Body.String(), "Allow")
}

// I5 — prompt=none with no session is answered on the CLIENT side: 302 to the
// redirect_uri with error=login_required, no login HTML ever served.
func TestSignInPromptNoneIsAnsweredClientSide(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	disc := e.discover(t)
	q := url.Values{
		"client_id":             {webClientID},
		"redirect_uri":          {authnRedirect},
		"response_type":         {"code"},
		"scope":                 {"openid"},
		"state":                 {"st-none"},
		"code_challenge":        {s256("flow-verifier")},
		"code_challenge_method": {"S256"},
		"prompt":                {"none"},
	}
	rec := e.do(http.MethodGet, pathOf(t, disc.AuthorizationEndpoint)+"?"+q.Encode(), nil, nil)
	require.Equal(t, http.StatusFound, rec.Code)
	loc, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	require.Equal(t, authnRedirect, loc.Scheme+"://"+loc.Host+loc.Path,
		"prompt=none must be answered to the client, got %q", loc)
	require.Equal(t, "login_required", loc.Query().Get("error"))
	require.Equal(t, "st-none", loc.Query().Get("state"))
	require.NotContains(t, rec.Body.String(), `name="identifier"`)
}

// I6 — prompt=consent re-presents A5 even when a grant covers the request.
func TestSignInPromptConsentRePrompts(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	disc := e.discover(t)
	verifier := randomVerifier(t)
	code := e.authorize(t, disc, webClientID, verifier)
	rec := e.do(http.MethodPost, pathOf(t, disc.TokenEndpoint), e.basic(webClientID), url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {authnRedirect},
		"code_verifier": {verifier},
	})
	require.Equal(t, http.StatusOK, rec.Code)

	loginURL := startFlow(t, e, url.Values{"prompt": {"consent"}})
	reqID := loginURL.Query().Get("authRequestID")
	target := loginURL.RequestURI()
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"continue"}, "identifier": {e.loginIdentifier},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code)
	target = pathOf(t, rec.Header().Get("Location"))
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"verify"}, "password": {e.loginPassword},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code)
	target = pathOf(t, rec.Header().Get("Location"))
	rec = e.do(http.MethodGet, target, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code, "prompt=consent must render A5 despite the grant")
	require.Contains(t, rec.Body.String(), "Allow")
}

// I7 — deny at A5: the client callback carries error=access_denied and no
// code, the auth request row is gone (baseline − 1) and the denial is audited.
func TestSignInDenyIsAuditedAndDeletesRow(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	loginURL := startFlow(t, e, nil)
	reqID := loginURL.Query().Get("authRequestID")
	target := loginURL.RequestURI()
	rec := e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"continue"}, "identifier": {e.loginIdentifier},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code)
	target = pathOf(t, rec.Header().Get("Location"))
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"verify"}, "password": {e.loginPassword},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code)

	baseline := e.countAuthn(t, `SELECT count(*) FROM authn.auth_requests WHERE tenant_id = $1`, e.tenantID)
	auditBaseline := e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log WHERE tenant_id = $1 AND action = 'authn.consent.denied'`, e.tenantID)

	target = pathOf(t, rec.Header().Get("Location"))
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"deny"},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code)
	loc, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	require.Equal(t, authnRedirect, loc.Scheme+"://"+loc.Host+loc.Path)
	require.Equal(t, "access_denied", loc.Query().Get("error"))
	require.Empty(t, loc.Query().Get("code"))
	require.Equal(t, "st-flow", loc.Query().Get("state"))
	require.Equal(t, baseline-1, e.countAuthn(t, `SELECT count(*) FROM authn.auth_requests WHERE tenant_id = $1`, e.tenantID))
	require.Equal(t, auditBaseline+1, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log WHERE tenant_id = $1 AND action = 'authn.consent.denied'`, e.tenantID))
}

// I8 — the login page carries the D11 security headers, and the CSP nonce on
// the page matches the one on the script tag it authorises.
func TestSignInSecurityHeadersOnLoginPage(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	loginURL := startFlow(t, e, nil)

	rec := e.do(http.MethodGet, loginURL.RequestURI(), nil, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	hdr := rec.Header()

	csp := hdr.Get("Content-Security-Policy")
	require.Contains(t, csp, "nonce-")
	require.Contains(t, csp, "require-trusted-types-for 'script'")
	require.Contains(t, csp, "trusted-types htmx")
	require.Contains(t, csp, "frame-ancestors 'none'")
	require.Equal(t, "nosniff", hdr.Get("X-Content-Type-Options"))
	require.Equal(t, "no-referrer", hdr.Get("Referrer-Policy"))
	require.Equal(t, "no-store", hdr.Get("Cache-Control"))

	m := regexp.MustCompile(`nonce-([A-Za-z0-9+/=_-]+)`).FindStringSubmatch(csp)
	require.Len(t, m, 2, "CSP carries no nonce directive: %q", csp)
	require.Contains(t, rec.Body.String(), `nonce="`+m[1]+`"`)
}

// I10 — PII boundary: a failed sign-in echoes no password and the captured
// slog output carries neither the identifier nor the password.
func TestSignInNeverEchoesOrLogsSecrets(t *testing.T) {
	var logBuf bytes.Buffer
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false, logOut: &logBuf})
	loginURL := startFlow(t, e, nil)
	reqID := loginURL.Query().Get("authRequestID")
	target := loginURL.RequestURI()
	rec := e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"continue"}, "identifier": {e.loginIdentifier},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code)
	target = pathOf(t, rec.Header().Get("Location"))
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"verify"}, "password": {"totally-wrong-password"},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code)
	rec = e.do(http.MethodGet, target, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotContains(t, rec.Body.String(), "totally-wrong-password")

	logs := logBuf.String()
	require.NotContains(t, logs, "totally-wrong-password")
	require.NotContains(t, logs, e.loginIdentifier)
}

// I11 — path mode end to end: the A2 redirect and the A5 form action both
// carry the /t/{slug} prefix through mount.
func TestSignInPathPrefixEndToEnd(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	loginURL := startFlow(t, e, nil)
	reqID := loginURL.Query().Get("authRequestID")
	prefix := "/t/" + e.slug

	target := loginURL.RequestURI()
	rec := e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"continue"}, "identifier": {e.loginIdentifier},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code)
	loc := rec.Header().Get("Location")
	require.True(t, strings.HasPrefix(loc, prefix+"/login"), "A2 redirect lost the prefix: %q", loc)

	target = pathOf(t, loc)
	rec = e.do(http.MethodGet, target, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `action="`+prefix+`/login?authRequestID=`+reqID+`"`)

	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"verify"}, "password": {e.loginPassword},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code)
	loc = rec.Header().Get("Location")
	require.True(t, strings.HasPrefix(loc, prefix+"/consent"), "consent redirect lost the prefix: %q", loc)

	rec = e.do(http.MethodGet, pathOf(t, loc), nil, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `action="`+prefix+`/consent?authRequestID=`+reqID+`"`)
}

// I12 — the verify endpoint is rate limited: an in-window burst is refused
// with 429 + Retry-After before it becomes a password oracle.
func TestSignInVerifyRateLimited(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	loginURL := startFlow(t, e, nil)
	reqID := loginURL.Query().Get("authRequestID")
	target := loginURL.RequestURI()
	rec := e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"continue"}, "identifier": {e.loginIdentifier},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code)
	target = pathOf(t, rec.Header().Get("Location"))

	var saw429 bool
	var attemptsAt429 int
	for i := 0; i < 12; i++ {
		rec = e.do(http.MethodPost, target, e.browser(), url.Values{
			"authRequestID": {reqID}, "action": {"verify"}, "password": {"wrong-" + string(rune('a'+i))},
		})
		if rec.Code == http.StatusTooManyRequests {
			saw429 = true
			require.Equal(t, "300", rec.Header().Get("Retry-After"))
			if err := e.sys.QueryRow(context.Background(),
				`SELECT attempts FROM authn.auth_requests WHERE tenant_id = $1 AND id = $2`,
				e.tenantID, reqID).Scan(&attemptsAt429); err != nil {
				t.Fatalf("read attempts at 429: %v", err)
			}
			break
		}
		require.Equal(t, http.StatusSeeOther, rec.Code, "attempt %d must fail closed, got %d", i+1, rec.Code)
	}
	require.True(t, saw429, "12 in-window verify POSTs were never rate limited")

	// 034b §4 I4 (F3): the 429 stands first, then RecordLoginFailure writes the
	// authn.login.failed row + its paired fact with reason=rate_limited — and
	// the throttle patches NO attempt column (032c D9).
	var attemptsAfter int
	if err := e.sys.QueryRow(context.Background(),
		`SELECT attempts FROM authn.auth_requests WHERE tenant_id = $1 AND id = $2`,
		e.tenantID, reqID).Scan(&attemptsAfter); err != nil {
		t.Fatalf("read attempts after 429: %v", err)
	}
	require.Equal(t, attemptsAt429, attemptsAfter, "the throttle must not touch the attempt columns")
	require.Equal(t, 1, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.login.failed'
		    AND payload->>'reason' = 'rate_limited'`,
		e.tenantID), "the throttle must write exactly one rate_limited row")
	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM authn.outbox
		  WHERE tenant_id = $1 AND subject = 'authn.v1.login.failed'
		    AND payload->>'reason' = 'rate_limited'`,
		e.tenantID), "the rate_limited fact must be paired in the outbox")
	require.Equal(t,
		e.countAuthn(t,
			`SELECT count(*) FROM authn.outbox
			  WHERE tenant_id = $1 AND subject = 'authn.v1.login.failed'`,
			e.tenantID),
		e.loginFactPair(t, "authn.v1.login.failed"),
		"every failed fact must share its event_id with one audit row")
}

// I5 (034b §4) — registration's direct session bypasses the login funnel: the
// hook lives inside SetAuthRequestAuthorized, which the A6 path never calls, so
// a completed registration establishes a session but writes NO login funnel row.
func TestLoginFunnelRegistrationWritesNoLoginRow(t *testing.T) {
	e := registerEnv(t)
	_, subject := e.registerAccount(t, "funnel-reg@example.test", "Funnel Reg", "password", itStrongPassword)
	require.NotEmpty(t, subject)

	require.Zero(t, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action IN ('authn.login.succeeded', 'authn.login.failed')`,
		e.tenantID), "registration's direct session must write no login funnel row")
	require.Zero(t, e.countAuthn(t,
		`SELECT count(*) FROM authn.outbox
		  WHERE tenant_id = $1 AND subject IN ('authn.v1.login.succeeded', 'authn.v1.login.failed')`,
		e.tenantID), "registration must append no login funnel fact")
	// The direct session itself is real — only the funnel rows are absent.
	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM authn.sessions WHERE tenant_id = $1`, e.tenantID))
}

// I14 — the prompt=none read guard: a row inserted directly with prompt='none'
// and an unfinished step is resolved by the engine, never re-prompted.
func TestSignInPromptNoneReadGuard(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	const aid = "01930000-0000-7000-8000-000000000101"
	_, err := e.sys.Exec(context.Background(), `INSERT INTO authn.auth_requests
		(tenant_id, region, id, client_id, response_type, redirect_uri, scopes, state, nonce,
		 code_challenge, code_challenge_method, prompt, amr, expires_at, step)
		VALUES ($1,$2,$3,$4,'code',$5,ARRAY['openid']::text[],'st-none','n-none',$6,'S256','none',ARRAY['pwd']::text[], now() + interval '10 minutes', 'identifier')`,
		e.tenantID, e.region, aid, webClientID, authnRedirect, s256("flow-verifier"))
	require.NoError(t, err)

	rec := e.do(http.MethodGet, "/t/"+e.slug+"/login?authRequestID="+aid, nil, nil)
	require.Equal(t, http.StatusSeeOther, rec.Code, "the read guard must redirect, body=%s", rec.Body.String())
	require.NotContains(t, rec.Body.String(), `name="identifier"`)

	// Follow to the engine callback: it resolves the request to the client.
	target := pathOf(t, rec.Header().Get("Location"))
	rec = e.do(http.MethodGet, target, nil, nil)
	require.Equal(t, http.StatusFound, rec.Code, "callback status=%d body=%s", rec.Code, rec.Body.String())
	loc, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	require.Equal(t, "interaction_required", loc.Query().Get("error"))
}

// I15 — the markup contract: WCAG labels, autocomplete hints, the .a-form
// wrapper and the identity block render through shell-auth + the a-* parts.
func TestSignInAccessibilityMarkup(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	loginURL := startFlow(t, e, nil)
	reqID := loginURL.Query().Get("authRequestID")

	rec := e.do(http.MethodGet, loginURL.RequestURI(), nil, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	require.Contains(t, body, `<label class="a-label" for="identifier">`)
	require.Contains(t, body, `autocomplete="username webauthn"`)
	require.Contains(t, body, `class="a-form"`)

	target := loginURL.RequestURI()
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"continue"}, "identifier": {e.loginIdentifier},
	})
	require.Equal(t, http.StatusSeeOther, rec.Code)
	rec = e.do(http.MethodGet, pathOf(t, rec.Header().Get("Location")), nil, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `autocomplete="current-password"`)
	require.Contains(t, rec.Body.String(), "Not you?")
}

// I16 — the terminal-error exit link is live-request-aware (§8 Q7, option A):
// an unknown id carries NO exit link (bare /login is a 404 — a link there
// loops), while a live id whose POST was refused links back to that request
// and following the link answers A1.
func TestSignInTerminalErrorExitLinkIsLiveAware(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})

	// (a) unknown id: terminal 404, no exit link — no loop.
	rec := e.do(http.MethodGet, "/t/"+e.slug+"/login?authRequestID=does-not-exist", nil, nil)
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.NotContains(t, rec.Body.String(), "Back to sign in")

	// (b) live id, origin-refused POST (403): the exit link carries the id.
	loginURL := startFlow(t, e, nil)
	reqID := loginURL.Query().Get("authRequestID")
	rec = e.do(http.MethodPost, loginURL.RequestURI(), nil, url.Values{
		"authRequestID": {reqID}, "action": {"continue"}, "identifier": {e.loginIdentifier},
	})
	require.Equal(t, http.StatusForbidden, rec.Code)
	want := `href="/t/` + e.slug + `/login?authRequestID=` + reqID + `">Back to sign in`
	require.Contains(t, rec.Body.String(), want)

	// Following that link lands on A1 — the exit leads back into the flow.
	rec = e.do(http.MethodGet, "/t/"+e.slug+"/login?authRequestID="+reqID, nil, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `name="identifier"`)
}
