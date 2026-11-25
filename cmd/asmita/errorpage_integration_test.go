//go:build integration

package main

// 032ed §13 integration proofs for A15 (auth error, two modes), A16 (session
// expired / continue) and the real login gate (I12, I13, I15). Everything runs
// the REAL composition (see account_sessions_integration_test.go's header for
// why the files are cmd/asmita's, §15 C28).

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

// I12 — A15's two modes. Attributable: the full outbound href is the row's
// STORED redirect_uri + the known error + the stored state — never
// error_description (§18 Q3 = A′); the description reaches the page only in
// the collapsed technical details. Non-registered: unattributable 400, no
// Return button, no redirect, no client name (§15 C26: the draft's "303 to
// exactly that URI" is wrong — §10 renders a button, so the proof asserts the
// full href instead of a Location header).
func TestAuthErrorAttribution(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	loginURL := startFlow(t, e, nil)
	reqID := loginURL.Query().Get("authRequestID")
	require.NotEmpty(t, reqID, "no authRequestID in %q", loginURL)

	page := "/t/" + e.slug + "/error?" + url.Values{
		"error":             {"access_denied"},
		"error_description": {"the user declined the request"},
		"authRequestID":     {reqID},
	}.Encode()
	const wantHref = `href="https://client.test/cb?error=access_denied&amp;state=st-flow"`

	rec := e.do(http.MethodGet, page, nil, nil)
	require.Equal(t, http.StatusBadRequest, rec.Code, "A15 status=%d body=%s", rec.Code, rec.Body.String())
	body := rec.Body.String()
	require.Contains(t, body, "<h1>You can&#39;t sign in right now</h1>")
	require.Contains(t, body, "Asmita Test Web couldn&#39;t complete the request.")
	require.Contains(t, body, ">Return to Asmita Test Web</a>")
	// The outbound href is the FULL stored uri + known error + stored state —
	// wantHref is exact, so error_description can never ride along.
	require.Contains(t, body, wantHref, "the outbound href must be exact")
	// The description reaches the page only in the collapsed details block.
	require.Contains(t, body, ">error_description</dt>")
	require.Contains(t, body, "the user declined the request")

	// The same row with a NON-registered stored uri ⇒ unattributable: generic
	// headline, no Return button, no redirect target, no client name.
	_, err := e.sys.Exec(context.Background(),
		`UPDATE authn.auth_requests SET redirect_uri='https://evil.example/cb' WHERE tenant_id=$1 AND id=$2`,
		e.tenantID, reqID)
	require.NoError(t, err, "swap the stored redirect_uri")

	rec = e.do(http.MethodGet, page, nil, nil)
	require.Equal(t, http.StatusBadRequest, rec.Code, "unattributable status=%d body=%s", rec.Code, rec.Body.String())
	body = rec.Body.String()
	require.Contains(t, body, "<h1>Something went wrong</h1>")
	require.Contains(t, body, "We couldn&#39;t complete that request. Please try again, or contact your admin.")
	require.NotContains(t, body, "Return to", "no Return button without attribution")
	require.NotContains(t, body, "evil.example", "the non-registered uri must never be forwarded")
	require.NotContains(t, body, "Asmita Test Web", "the client name must not leak")
	require.NotContains(t, body, "Technical details", "no details without attribution")
}

// I13 — A16. A live stored request ⇒ the stored-step label and a primary
// Continue carrying that exact id, plus the registered Cancel (§15 C29: the
// draft's "200" is wrong — A16 answers 401). A consumed row ⇒ the fallback
// sentence and no link at all.
func TestSessionExpiredContinuation(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	loginURL := startFlow(t, e, nil)
	reqID := loginURL.Query().Get("authRequestID")
	require.NotEmpty(t, reqID, "no authRequestID in %q", loginURL)

	page := "/t/" + e.slug + "/error?" + url.Values{
		"error":         {"login_required"},
		"authRequestID": {reqID},
	}.Encode()

	rec := e.do(http.MethodGet, page, nil, nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code, "A16 status=%d body=%s", rec.Code, rec.Body.String())
	body := rec.Body.String()
	require.Contains(t, body, "<h1>Your session has expired</h1>")
	require.Contains(t, body, "Sign in again to continue where you left off.")
	require.Contains(t, body, "You were about to: sign in")
	require.Contains(t, body, `href="/t/`+e.slug+`/login?authRequestID=`+reqID+`"`)
	require.Contains(t, body, ">Sign in and continue</a>")
	// The registered Cancel carries the same outbound shape as A15's Return.
	require.Contains(t, body, `href="https://client.test/cb?error=access_denied&amp;state=st-flow"`)
	require.Contains(t, body, ">Cancel</a>")

	// Consumed ⇒ unattributable: no link, the fallback sentence instead.
	_, err := e.sys.Exec(context.Background(),
		`UPDATE authn.auth_requests SET done=true WHERE tenant_id=$1 AND id=$2`, e.tenantID, reqID)
	require.NoError(t, err, "consume the row")

	rec = e.do(http.MethodGet, page, nil, nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code, "consumed status=%d body=%s", rec.Code, rec.Body.String())
	body = rec.Body.String()
	require.Contains(t, body, "Return to the app you were using and try again.")
	require.NotContains(t, body, "Sign in and continue")
	require.NotContains(t, body, "?authRequestID=", "no dead Continue link")
	require.NotContains(t, body, "You were about to:", "no pending-action line without a live row")
}

// I15 — the real gate redirect and an injected description. The gate carries
// ONLY error=login_required (no error_description), renders A16's banner +
// fallback with no raw code and no `Sign in first.` anywhere; a server_error
// with an HTML description renders unattributable with that description absent
// from the body entirely.
func TestErrorPageGateAndInjection(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})

	// The real gate: no session on /account ⇒ the error page, nothing else.
	gate := e.do(http.MethodGet, accountURL(e, "/account"), nil, nil)
	require.Equal(t, http.StatusFound, gate.Code, "gate status=%d body=%s", gate.Code, gate.Body.String())
	require.Equal(t, "/t/"+e.slug+"/error?error=login_required", gate.Header().Get("Location"),
		"the gate must carry the code only — no error_description")

	rec := e.do(http.MethodGet, gate.Header().Get("Location"), nil, nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code, "A16 status=%d body=%s", rec.Code, rec.Body.String())
	body := rec.Body.String()
	require.Contains(t, body, "<h1>Your session has expired</h1>")
	require.Contains(t, body, "Sign in again to continue where you left off.")
	require.Contains(t, body, "Return to the app you were using and try again.")
	require.NotContains(t, body, "login_required", "the raw code must never render")
	require.NotContains(t, body, "Sign in first.", "the removed description must never render")
	require.NotContains(t, body, "You were about to:", "no pending-action line without a live row")

	// An injected error_description never reaches the body (unattributable:
	// no live row, so no details block either).
	injected := "/t/" + e.slug + "/error?" + url.Values{
		"error":             {"server_error"},
		"error_description": {"<script>alert(1)</script>"},
	}.Encode()
	rec = e.do(http.MethodGet, injected, nil, nil)
	require.Equal(t, http.StatusBadRequest, rec.Code, "injected status=%d body=%s", rec.Code, rec.Body.String())
	body = rec.Body.String()
	require.Contains(t, body, "<h1>Something went wrong</h1>")
	require.NotContains(t, body, "alert(1)", "the injected description must be absent from the body")
	require.NotContains(t, body, "<script>", "no markup from the description may render")
}
