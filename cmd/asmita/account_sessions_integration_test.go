//go:build integration

package main

// 032ed §13 integration proofs for the B8 sessions list and the B9 connected
// apps list (I1–I6), the account shell's final nav (I14) and the location
// policy chain (I16). Every test drives the REAL composition — gateway router
// → tenant middleware (G1 Effective) → mount → Flows → session.Store /
// contract seams → Postgres — the way a browser does. The design's §12 file
// table named modules/authn/internal/flows/; an integration proof cannot live
// there (the harness, the OIDC env and the directory pools are cmd/asmita's),
// so the files land here instead (§15 C28).

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/VinodAtwal/Asmita/modules/authn"
	"github.com/VinodAtwal/Asmita/modules/directory"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// sessionID is the raw session id behind a sessionCookieHeader request map.
func sessionID(t *testing.T, cookie map[string]string) string {
	t.Helper()
	v, ok := cookie["Cookie"]
	require.True(t, ok, "no Cookie header in %v", cookie)
	id := strings.TrimPrefix(v, "asmita_session=")
	require.NotEqual(t, v, id, "cookie %q carries no session id", v)
	return id
}

// tableRow returns the account-list table row that carries needle.
func tableRow(t *testing.T, body, needle string) string {
	t.Helper()
	for _, row := range strings.Split(body, `<tr class="a-table__row">`) {
		if strings.Contains(row, needle) {
			return row
		}
	}
	t.Fatalf("no table row carries %q", needle)
	return ""
}

// navBlock extracts the account shell's nav element — the shipped
// accountNavItems() list and nothing else.
func navBlock(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, `<nav id="shell-account-nav"`)
	require.GreaterOrEqual(t, start, 0, "account nav not rendered")
	rest := body[start:]
	end := strings.Index(rest, "</nav>")
	require.GreaterOrEqual(t, end, 0, "account nav not closed")
	return rest[:end]
}

// seedSessionLocation writes the stored device location the read model renders
// (the test env's trusted-header resolver stores none — there is no geoip
// source), so the proof is pinned to the DATABASE value.
func seedSessionLocation(t *testing.T, e *oidcEnv, country, city string, ids ...string) {
	t.Helper()
	_, err := e.sys.Exec(context.Background(), `
UPDATE authn.session_devices SET location_country=$3, location_city=$4
WHERE tenant_id=$1 AND session_id = ANY($2::text[])`, e.tenantID, ids, country, city)
	require.NoError(t, err, "seed session location")
}

// insertSessionDevice gives an inserted session its own stored device row (the
// session insert writes none), so a cross-subject location can be asserted
// absent (PII, STRUCTURE rule 7).
func insertSessionDevice(t *testing.T, e *oidcEnv, id, country, city string) {
	t.Helper()
	_, err := e.sys.Exec(context.Background(), `
INSERT INTO authn.session_devices
  (tenant_id, region, session_id, ua_family, os_family, device_type, browser, is_mobile,
   location_country, location_city, location_source)
VALUES ($1, $2, $3, 'Chrome', 'Linux', 'desktop', 'Chrome', false, $4, $5, 'geoip')`,
		e.tenantID, e.region, id, country, city)
	require.NoError(t, err, "insert session device")
}

// I1 — B8 lists both of the caller's sessions with `Current` on the right row
// (Sign out there, Revoke on the other); a second subject's session never
// appears — the subject is read from the verified session, never the request.
func TestAccountSessionsListAndSubjectScope(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	first := accountSession(t, e)
	second := accountSession(t, e)
	other := insertSession(t, e, "subject-other", time.Hour, 24*time.Hour, true)

	rec := e.do(http.MethodGet, accountURL(e, "/account/sessions"), first, nil)
	require.Equal(t, http.StatusOK, rec.Code, "sessions status=%d body=%s", rec.Code, rec.Body.String())
	body := rec.Body.String()

	firstID, secondID := sessionID(t, first), sessionID(t, second)
	require.Contains(t, body, `value="`+firstID+`"`, "the caller's own sessions must be listed")
	require.Contains(t, body, `value="`+secondID+`"`)
	require.NotContains(t, body, other, "another subject's session must never render")

	// Exactly one Current marker, on the caller's own row, with Sign out there
	// and Revoke on the other row.
	require.Equal(t, 1, strings.Count(body, "This device ●"), "exactly one Current marker")
	currentRow := tableRow(t, body, `value="`+firstID+`"`)
	require.Contains(t, currentRow, "This device ●")
	require.Contains(t, currentRow, `name="action" value="sign_out"`)
	otherRow := tableRow(t, body, `value="`+secondID+`"`)
	require.NotContains(t, otherRow, "This device ●")
	require.Contains(t, otherRow, `name="action" value="revoke"`)

	// Revoke-all renders with two sessions (U3's live side).
	require.Contains(t, body, `id="revoke-all-sessions"`)
}

// I2 — a per-row revoke ends exactly that row (gone from the page, absent from
// the read model); a second revoke of the same id is a 404, never a fake
// success — ownership is re-derived per request.
func TestAccountSessionsRevokeRow(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	first := accountSession(t, e)
	second := accountSession(t, e)
	secondID := sessionID(t, second)

	rec := e.do(http.MethodPost, accountURL(e, "/account/sessions"), withOrigin(first),
		url.Values{"action": {"revoke"}, "session_id": {secondID}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "revoke status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "revoked=1")
	require.Equal(t, 1, e.activeSessions(t, authn.SeedSubject), "only the caller's session survives")

	page := e.do(http.MethodGet, accountURL(e, "/account/sessions")+"?revoked=1", first, nil)
	require.Equal(t, http.StatusOK, page.Code, "list status=%d body=%s", page.Code, page.Body.String())
	body := page.Body.String()
	require.Contains(t, body, "Session revoked.")
	require.NotContains(t, body, secondID, "the revoked row must be gone")
	require.NotContains(t, body, "revoke-all-sessions", "one session left ⇒ revoke-all hidden")

	rec = e.do(http.MethodPost, accountURL(e, "/account/sessions"), withOrigin(first),
		url.Values{"action": {"revoke"}, "session_id": {secondID}})
	require.Equal(t, http.StatusNotFound, rec.Code, "a second revoke must be 404, body=%s", rec.Body.String())
	require.Equal(t, 1, e.activeSessions(t, authn.SeedSubject), "the live session must be untouched")
}

// I3 — revoke-all ends every OTHER session and leaves the caller's own
// resolvable; repeating it with no other sessions is a no-op that still PRGs.
func TestAccountSessionsRevokeAll(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	first := accountSession(t, e)
	second := accountSession(t, e)
	secondID := sessionID(t, second)

	rec := e.do(http.MethodPost, accountURL(e, "/account/sessions"), withOrigin(first),
		url.Values{"action": {"revoke_all"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "revoke-all status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "revoked=all")
	require.Equal(t, 1, e.activeSessions(t, authn.SeedSubject), "exactly the current session survives")

	page := e.do(http.MethodGet, accountURL(e, "/account/sessions")+"?revoked=all", first, nil)
	require.Equal(t, http.StatusOK, page.Code, "list status=%d body=%s", page.Code, page.Body.String())
	require.Contains(t, page.Body.String(), "All other sessions were signed out.")
	require.NotContains(t, page.Body.String(), secondID, "the other session must be gone from the list")

	// The other browser is signed out: its session no longer resolves.
	gone := e.do(http.MethodGet, accountURL(e, "/account"), second, nil)
	require.Equal(t, http.StatusFound, gone.Code, "the other session must be gone, status=%d", gone.Code)
	require.Contains(t, gone.Header().Get("Location"), "error=login_required")

	// No other sessions left: RevokeAllOthers is a no-op returning success.
	rec = e.do(http.MethodPost, accountURL(e, "/account/sessions"), withOrigin(first),
		url.Values{"action": {"revoke_all"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "a no-op revoke-all must still PRG, body=%s", rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "revoked=all")
	require.Equal(t, 1, e.activeSessions(t, authn.SeedSubject), "the caller's session must survive a no-op")
}

// I4 — the location cell renders the STORED device row (the test env stores no
// location of its own, so the value can only come from the database) and only
// on the caller's own rows: another subject's stored city never appears (PII,
// STRUCTURE rule 7).
func TestAccountSessionsLocationFromStoredRow(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	first := accountSession(t, e)
	second := accountSession(t, e)
	other := insertSession(t, e, "subject-other", time.Hour, 24*time.Hour, true)
	insertSessionDevice(t, e, other, "FR", "Paris")
	seedSessionLocation(t, e, "DE", "Berlin", sessionID(t, first), sessionID(t, second))

	rec := e.do(http.MethodGet, accountURL(e, "/account/sessions"), first, nil)
	require.Equal(t, http.StatusOK, rec.Code, "sessions status=%d body=%s", rec.Code, rec.Body.String())
	body := rec.Body.String()
	require.Equal(t, 2, strings.Count(body, `<td class="a-table__td">Berlin, DE</td>`),
		"both own rows must render the stored location (body=%s)", body)
	require.Zero(t, strings.Count(body, "Paris"), "another subject's stored city must never render")
	require.NotContains(t, body, other, "another subject's session must never render")
	require.Contains(t, body, "Location is approximate (from IP).")
}

// I5 — the B9 list shows the grant a completed OIDC exchange wrote; revoke
// removes it from every revoked=false read (ListGrants and GrantCovers share
// that one filter) and audits exactly one authn.grant.revoked row (§15 C27:
// the draft's `authn.session.grant_revoked` name was wrong).
func TestAccountAppsRevokeGrant(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})

	// The caller's account session comes FIRST: the exchange below writes the
	// grant (linkGrant), and once it exists GrantCovers skips consent — so a
	// sign-in driven after it would never reach the consent landing.
	cookie := accountSession(t, e)

	// A completed authorize + token exchange writes the grant (linkGrant).
	disc := e.discover(t)
	verifier := randomVerifier(t)
	code := e.authorize(t, disc, webClientID, verifier)
	tok := e.exchangeCode(t, disc, webClientID, verifier, code)
	require.Equal(t, http.StatusOK, tok.Code, "token status=%d body=%s", tok.Code, tok.Body.String())

	const liveGrants = `SELECT count(*) FROM authn.grants WHERE tenant_id=$1 AND subject=$2 AND client_id=$3 AND revoked=false`
	const deadGrants = `SELECT count(*) FROM authn.grants WHERE tenant_id=$1 AND subject=$2 AND client_id=$3 AND revoked=true`
	require.Equal(t, 1, e.countAuthn(t, liveGrants, e.tenantID, authn.SeedSubject, webClientID),
		"the exchange must write one live grant")

	page := e.do(http.MethodGet, accountURL(e, "/account/apps"), cookie, nil)
	require.Equal(t, http.StatusOK, page.Code, "apps status=%d body=%s", page.Code, page.Body.String())
	body := page.Body.String()
	require.Contains(t, body, `<h2 class="a-panel__heading">Asmita Test Web</h2>`)
	require.Contains(t, body, "Authorized ")
	// The exchanged scopes reach the page as the plain-language summary; the
	// exact date / em-dash rendering is U8's unit proof. linkGrant wrote
	// last_used_at=now(), so this cell must carry the date, never the em dash
	// (§15 C33).
	require.Contains(t, body, "Last used ")
	require.NotContains(t, body, "Last used —")
	require.Contains(t, body, `<span class="a-scope__name">offline_access</span>`)

	// Revoke ⇒ PRG + the grant gone from every revoked=false read + one audit row.
	rec := e.do(http.MethodPost, accountURL(e, "/account/apps"), withOrigin(cookie),
		url.Values{"action": {"revoke"}, "client_id": {webClientID}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "revoke status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "revoked=1")
	require.Equal(t, 0, e.countAuthn(t, liveGrants, e.tenantID, authn.SeedSubject, webClientID),
		"the live read must be empty after the revoke")
	require.Equal(t, 1, e.countAuthn(t, deadGrants, e.tenantID, authn.SeedSubject, webClientID),
		"exactly one soft-revoked row")
	require.Equal(t, 1, e.countAudit(t, `
SELECT count(*) FROM audit.audit_log WHERE tenant_id=$1 AND action='authn.grant.revoked'`,
		e.tenantID), "exactly one authn.grant.revoked audit row")

	// The page shows the notice + empty state, and a repeat revoke is 404.
	page = e.do(http.MethodGet, accountURL(e, "/account/apps")+"?revoked=1", cookie, nil)
	require.Equal(t, http.StatusOK, page.Code, "apps status=%d body=%s", page.Code, page.Body.String())
	require.Contains(t, page.Body.String(), "Access revoked. The app can no longer use your account.")
	require.Contains(t, page.Body.String(), "No apps have access to your account")

	rec = e.do(http.MethodPost, accountURL(e, "/account/apps"), withOrigin(cookie),
		url.Values{"action": {"revoke"}, "client_id": {webClientID}})
	require.Equal(t, http.StatusNotFound, rec.Code, "a second revoke must be 404, body=%s", rec.Body.String())
}

// I6 — a cross-subject revoke is a 404 and removes nothing: the ownership check
// re-derives the caller's OWN grant list per request.
func TestAccountAppsRevokeCrossSubject(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	ctx := context.Background()

	disc := e.discover(t)
	verifier := randomVerifier(t)
	code := e.authorize(t, disc, webClientID, verifier)
	require.Equal(t, http.StatusOK, e.exchangeCode(t, disc, webClientID, verifier, code).Code,
		"the first subject's exchange must write its grant")

	// A second subject with a live session of their own.
	subjectB := uuid.NewString()
	identB := "b-" + uuid.NewString()[:8] + "@example.test"
	passB := "correct-horse-battery-staple-b"
	tnt := directorycontract.Tenant{ID: e.tenantID, Region: e.region}
	require.NoError(t, directory.NewProvisioner(e.sys).EnsureSeedUser(ctx, tnt, subjectB))
	require.NoError(t, seedSignInCredential(ctx, e.sys, tnt, subjectB, identB, passB))
	e.loginIdentifier, e.loginPassword = identB, passB
	cookieB := accountSession(t, e)

	// B never granted it-web: their revoke is a 404…
	rec := e.do(http.MethodPost, accountURL(e, "/account/apps"), withOrigin(cookieB),
		url.Values{"action": {"revoke"}, "client_id": {webClientID}})
	require.Equal(t, http.StatusNotFound, rec.Code, "a cross-subject revoke must be 404, body=%s", rec.Body.String())

	// …and the first subject's grant is untouched.
	require.Equal(t, 1, e.countAuthn(t, `
SELECT count(*) FROM authn.grants WHERE tenant_id=$1 AND subject=$2 AND revoked=false`,
		e.tenantID, authn.SeedSubject), "the cross-subject revoke must remove nothing")
}

// I14 — the final accountNavItems() on the wire: exactly the ten shipped
// items, in order, every one resolving to a live route, Danger zone LAST
// (E32/A, 033 D11).
func TestAccountNavFinalList(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	cookie := accountSession(t, e)

	rec := e.do(http.MethodGet, accountURL(e, "/account"), cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code, "account status=%d body=%s", rec.Code, rec.Body.String())
	nav := navBlock(t, rec.Body.String())
	require.Equal(t, 10, strings.Count(nav, "<li>"), "the final nav has ten items (nav=%s)", nav)

	paths := []string{
		"/account", "/account/profile", "/account/password", "/account/identifiers",
		"/account/passkeys", "/account/authenticator", "/account/backup-codes",
		"/account/sessions", "/account/apps", "/account/danger",
	}
	last := -1
	for _, p := range paths {
		href := `href="/t/` + e.slug + p + `"`
		idx := strings.Index(nav, href)
		require.Greater(t, idx, last, "nav item %q out of order (nav=%s)", p, nav)
		last = idx
		page := e.do(http.MethodGet, "/t/"+e.slug+p, cookie, nil)
		require.Equal(t, http.StatusOK, page.Code, "nav route %s status=%d body=%s", p, page.Code, page.Body.String())
	}
	// Danger zone is the last nav entry.
	require.Equal(t, last, strings.LastIndex(nav, `href="/t/`+e.slug+`/account/danger"`),
		"Danger zone must be the last nav item")
}

// I16 — the 022b §B8 Q5 chain, end to end (§18 Q4 = A): the request-scoped
// Effective (G1 middleware → r.Context() → session store) reaches
// ListSessions, so a tenant policy of authn.session.location.enabled=false
// overrides a STORED location and the default true renders it — the one link
// no unit test covers.
func TestAccountSessionsLocationPolicyChain(t *testing.T) {
	// Off: the policy is seeded before the first request resolves config
	// (confres caches per tenant for 60s and each env owns a fresh cache).
	eOff := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	setTenantPolicies(t, eOff, `{"authn.session.location.enabled":false}`)
	firstOff := accountSession(t, eOff)
	secondOff := accountSession(t, eOff)
	seedSessionLocation(t, eOff, "DE", "Berlin", sessionID(t, firstOff), sessionID(t, secondOff))

	rec := eOff.do(http.MethodGet, accountURL(eOff, "/account/sessions"), firstOff, nil)
	require.Equal(t, http.StatusOK, rec.Code, "sessions status=%d body=%s", rec.Code, rec.Body.String())
	body := rec.Body.String()
	require.Equal(t, 2, strings.Count(body, `<td class="a-table__td">Unknown</td>`),
		"every row must render Unknown while the policy is off (body=%s)", body)
	require.Contains(t, body, "Location is approximate (from IP).")

	// On: the default (true) renders the same stored rows as City, Country.
	// A second env in the SAME test signs in as its OWN subject: SeedSubject's
	// global PK already belongs to eOff's live tenant (ensureSignInFixture's
	// sibling case leaves it alone), so the constant fixture has no credential
	// under this tenant — the cross-subject pattern from I6.
	eOn := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	ctx := context.Background()
	subjectOn := uuid.NewString()
	identOn := "on-" + uuid.NewString()[:8] + "@example.test"
	tntOn := directorycontract.Tenant{ID: eOn.tenantID, Region: eOn.region}
	require.NoError(t, directory.NewProvisioner(eOn.sys).EnsureSeedUser(ctx, tntOn, subjectOn))
	require.NoError(t, seedSignInCredential(ctx, eOn.sys, tntOn, subjectOn, identOn, eOn.loginPassword))
	eOn.loginIdentifier = identOn
	firstOn := accountSession(t, eOn)
	secondOn := accountSession(t, eOn)
	seedSessionLocation(t, eOn, "DE", "Berlin", sessionID(t, firstOn), sessionID(t, secondOn))

	rec = eOn.do(http.MethodGet, accountURL(eOn, "/account/sessions"), firstOn, nil)
	require.Equal(t, http.StatusOK, rec.Code, "sessions status=%d body=%s", rec.Code, rec.Body.String())
	require.Equal(t, 2, strings.Count(rec.Body.String(), `<td class="a-table__td">Berlin, DE</td>`),
		"the default policy must render the stored location (body=%s)", rec.Body.String())
}
