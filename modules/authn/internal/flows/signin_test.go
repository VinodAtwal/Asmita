package flows

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/ratelimit"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// --- fakes -----------------------------------------------------------------

// fakeSignIn is an in-memory SignInStore with error injection and write
// recording. Every method honours the real store's not-found contract.
type fakeSignIn struct {
	states    map[string]*opstorage.SignInState
	loadErr   error // injected for the state load
	updateErr error
	proofErr  error
	denyErr   error
	authErr   error
	failErr   error // injected for FailSignInAttempt
	recordErr error // injected for RecordLoginFailure
	updates   []opstorage.SignInStep
	proofs    []opstorage.SignInProof
	auths     []authCall
	denies    []string
	failures  []loginFailureCall // FailSignInAttempt records
	records   []loginFailureCall // RecordLoginFailure records
}

// loginFailureCall is one recorded authn.login.failed write.
type loginFailureCall struct {
	id           string
	reason       string
	attempts     int // -1 when the throttle path touched no attempt column
	identifierFP string
}

type authCall struct {
	id      string
	subject string
	amr     []string
	acr     string
	aal     int
}

func newFakeSignIn(states ...opstorage.SignInState) *fakeSignIn {
	f := &fakeSignIn{states: map[string]*opstorage.SignInState{}}
	for i := range states {
		st := states[i]
		f.states[st.ID] = &st
	}
	return f
}

func (f *fakeSignIn) SignInState(_ context.Context, _ tenancy.Tenant, id string) (opstorage.SignInState, error) {
	if f.loadErr != nil {
		return opstorage.SignInState{}, f.loadErr
	}
	st, ok := f.states[id]
	if !ok {
		return opstorage.SignInState{}, opstorage.ErrAuthRequestNotFound
	}
	return *st, nil
}

func (f *fakeSignIn) UpdateSignIn(_ context.Context, _ tenancy.Tenant, id string, p opstorage.SignInStep) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	st, ok := f.states[id]
	if !ok || st.Done || st.Expired {
		return opstorage.ErrAuthRequestNotFound
	}
	f.updates = append(f.updates, p)
	if p.Step != nil {
		st.Step = *p.Step
	}
	if p.Identifier != nil {
		st.Identifier = *p.Identifier
	}
	if p.Method != nil {
		st.Method = *p.Method
	}
	if p.Attempts != nil {
		st.Attempts = *p.Attempts
	}
	if p.LastError != nil {
		st.LastError = *p.LastError
	}
	return nil
}

// FailSignInAttempt mirrors UpdateSignIn's not-found contract and applies the
// attempt patch alongside its recorded failure call (034b §3.1 F1/F2).
func (f *fakeSignIn) FailSignInAttempt(_ context.Context, _ tenancy.Tenant, id, reason string, attempts int, identifierFP string) error {
	if f.failErr != nil {
		return f.failErr
	}
	st, ok := f.states[id]
	if !ok || st.Done || st.Expired {
		return opstorage.ErrAuthRequestNotFound
	}
	st.Attempts = attempts
	st.LastError = reason
	f.failures = append(f.failures, loginFailureCall{id: id, reason: reason, attempts: attempts, identifierFP: identifierFP})
	return nil
}

// RecordLoginFailure records the throttle row WITHOUT touching the attempt
// columns (034b §3.1 F3/F4).
func (f *fakeSignIn) RecordLoginFailure(_ context.Context, _ tenancy.Tenant, id, reason string, identifierFP string) error {
	if f.recordErr != nil {
		return f.recordErr
	}
	st, ok := f.states[id]
	if !ok || st.Done || st.Expired {
		return opstorage.ErrAuthRequestNotFound
	}
	f.records = append(f.records, loginFailureCall{id: id, reason: reason, attempts: -1, identifierFP: identifierFP})
	return nil
}

func (f *fakeSignIn) SetSignInProof(_ context.Context, _ tenancy.Tenant, id string, p opstorage.SignInProof) error {
	if f.proofErr != nil {
		return f.proofErr
	}
	st, ok := f.states[id]
	if !ok || st.Done || st.Expired {
		return opstorage.ErrAuthRequestNotFound
	}
	f.proofs = append(f.proofs, p)
	st.Subject = p.Subject
	st.AMR = p.AMR
	st.AAL = p.AAL
	at := p.AuthTime
	st.AuthTime = &at
	st.Step = p.NextStep
	st.LastError = ""
	st.Attempts = 0
	return nil
}

func (f *fakeSignIn) DenyAuthRequest(_ context.Context, _ tenancy.Tenant, id, reason string) (string, error) {
	if f.denyErr != nil {
		return "", f.denyErr
	}
	st, ok := f.states[id]
	if !ok {
		return "", opstorage.ErrAuthRequestNotFound
	}
	f.denies = append(f.denies, reason)
	loc := st.RedirectURI
	sep := "?"
	if strings.Contains(loc, "?") {
		sep = "&"
	}
	loc += sep + "error=access_denied&state=" + st.State
	delete(f.states, id)
	return loc, nil
}

func (f *fakeSignIn) SetAuthRequestAuthorized(_ context.Context, _ tenancy.Tenant, id, subject string, amr []string, acr string, aal int, _ time.Time, _ session.SessionInput) (session.Session, error) {
	if f.authErr != nil {
		return session.Session{}, f.authErr
	}
	st, ok := f.states[id]
	if !ok || st.Done {
		return session.Session{}, opstorage.ErrAuthRequestNotFound
	}
	f.auths = append(f.auths, authCall{id: id, subject: subject, amr: amr, acr: acr, aal: aal})
	st.Done = true
	st.Subject = subject
	return session.Session{
		ID: "sess-" + id, Subject: subject, Active: true,
		ExpiresAt: time.Now().Add(12 * time.Hour),
	}, nil
}

// fakeCreds is a CredentialVerifier with a fixed answer per identifier.
type fakeCreds struct {
	subject string
	err     error
	calls   int
	lastID  string
	lastPW  string
}

func (f *fakeCreds) VerifyPassword(_ context.Context, _, identifier, password string) (string, error) {
	f.calls++
	f.lastID = identifier
	f.lastPW = password
	if f.err != nil {
		return "", f.err
	}
	return f.subject, nil
}

// VerifyPasswordForSubject mirrors the fixed answer for the subject-keyed
// re-check (033 D23/O15-A): nil err ⇒ success, else the configured error.
func (f *fakeCreds) VerifyPasswordForSubject(_ context.Context, _, subject, password string) error {
	f.calls++
	f.lastID = subject
	f.lastPW = password
	return f.err
}

// fakeGrants is a GrantReader with a fixed answer.
type fakeGrants struct {
	covers bool
	err    error
	calls  int
}

func (f *fakeGrants) GrantCovers(_ context.Context, _, _ string, _ []string) (bool, error) {
	f.calls++
	return f.covers, f.err
}

// staticLimiter lets tests drive the limiter without a real window.
type staticLimiter struct {
	allow bool
	calls int
	keys  []string
}

func (l *staticLimiter) Allow(key string) bool {
	l.calls++
	l.keys = append(l.keys, key)
	return l.allow
}

// --- harness ---------------------------------------------------------------

// testEnv is one flows handler wired with fakes, served through the same
// context seeding mount performs (tenant + path prefix) and the same
// SecurityHeaders wrap production uses (the nonce).
type testEnv struct {
	h      http.Handler
	signin *fakeSignIn
	creds  *fakeCreds
	grants *fakeGrants
	lim    *staticLimiter
	logs   *bytes.Buffer
	// eff is the Effective seeded on every request ctx (032d D14 harness);
	// noEffective probes the absent-config deny-closed path (U30).
	eff         tenantconfig.Effective
	noEffective bool
}

const testTenantSlug = "acme"

// testTenant is the tenant every fake-store call runs under.
var testTenant = tenancy.Tenant{ID: "tenant-1", Region: "local"}

func newTestEnv(t *testing.T, mutate func(Deps) Deps, states ...opstorage.SignInState) *testEnv {
	t.Helper()
	env := &testEnv{
		signin: newFakeSignIn(states...),
		creds:  &fakeCreds{subject: "user-1"},
		grants: &fakeGrants{covers: false},
		lim:    &staticLimiter{allow: true},
		logs:   &bytes.Buffer{},
	}
	deps := Deps{
		Callback: func(_ context.Context, id string) string {
			return "https://op.test/authorize/callback?id=" + id
		},
		Log:          slog.New(slog.NewTextHandler(env.logs, nil)),
		Credentials:  env.creds,
		SignIn:       env.signin,
		Grants:       env.grants,
		LoginLimiter: env.lim,
	}
	if mutate != nil {
		deps = mutate(deps)
	}
	inner := Handler(deps)
	// Seed the same context values mount seeds, then wrap with the production
	// security-header middleware so the nonce reaches ui.Render.
	env.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := issuer.WithTenant(r.Context(), tenancy.Tenant{ID: "tenant-1", Region: "local"}, testTenantSlug)
		ctx = issuer.WithPathPrefix(ctx, "/t/"+testTenantSlug)
		// 032d D14: mount resolves the tenant Effective onto the ctx (deny-by-
		// absence contract); the harness mirrors it unless a test opts out to
		// probe the absent-config path (U30).
		if !env.noEffective {
			ctx = tenantconfig.WithEffective(ctx, env.eff)
		}
		// mount strips the tenant prefix from every route but /login (mount.go
		// stripTenantPrefix); the harness does the same so the handler sees the
		// path shape production gives it.
		r = r.WithContext(ctx)
		if p := "/t/" + testTenantSlug; r.URL.Path != p+"/login" && strings.HasPrefix(r.URL.Path, p) {
			r.URL.Path = strings.TrimPrefix(r.URL.Path, p)
		}
		ui.SecurityHeaders(inner).ServeHTTP(w, r)
	})
	return env
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
}

// do issues a request against the env; the returned recorder is the proof.
func (e *testEnv) do(t *testing.T, method, target string, form map[string]string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var body *strings.Reader
	if form != nil {
		vals := make([]string, 0, len(form))
		for k, v := range form {
			vals = append(vals, url.QueryEscape(k)+"="+url.QueryEscape(v))
		}
		body = strings.NewReader(strings.Join(vals, "&"))
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(method, target, body)
	req.Host = "app.test"
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

// seedState is the row every happy-path test starts from.
func seedState(id string) opstorage.SignInState {
	return opstorage.SignInState{
		Tenant:      tenancy.Tenant{ID: "tenant-1", Region: "local"},
		ID:          id,
		ClientID:    "client-1",
		ClientName:  "Acme App",
		RedirectURI: "https://app.test/cb",
		State:       "st-1",
		Scopes:      []string{"openid", "profile"},
		Step:        "identifier",
		Method:      "password",
	}
}

// originOK is the passing Origin for same-origin POSTs (r.Host = app.test).
var originOK = map[string]string{"Origin": "https://app.test"}

func loginURL(id string) string { return "/t/" + testTenantSlug + "/login?authRequestID=" + id }

func consentURL(id string) string { return "/t/" + testTenantSlug + "/consent?authRequestID=" + id }

// requireStatus fails the test unless the recorder's code matches.
func requireStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status = %d, want %d; body=%.200s", rec.Code, want, rec.Body.String())
	}
}

// requireBody fails the test unless the body contains every needle.
func requireBody(t *testing.T, rec *httptest.ResponseRecorder, needles ...string) {
	t.Helper()
	for _, n := range needles {
		if !strings.Contains(rec.Body.String(), n) {
			t.Fatalf("body missing %q; body=%.400s", n, rec.Body.String())
		}
	}
}

// requireNoBody fails the test if the body contains any needle.
func requireNoBody(t *testing.T, rec *httptest.ResponseRecorder, needles ...string) {
	t.Helper()
	for _, n := range needles {
		if strings.Contains(rec.Body.String(), n) {
			t.Fatalf("body must not contain %q; body=%.400s", n, rec.Body.String())
		}
	}
}

// requireRedirect checks a 303's Location.
func requireRedirect(t *testing.T, rec *httptest.ResponseRecorder, want string) {
	t.Helper()
	requireStatus(t, rec, http.StatusSeeOther)
	if loc := rec.Header().Get("Location"); loc != want {
		t.Fatalf("Location = %q, want %q", loc, want)
	}
}

// errStore double returns a non-not-found error (C5's server-fault branch).
var errStore = errors.New("db down")

// --- U1–U3: terminal 404 for a missing/expired request (single message) ----

func TestLoginGETNoAuthRequestID(t *testing.T) {
	env := newTestEnv(t, nil, seedState("req-1"))
	rec := env.do(t, http.MethodGet, "/t/acme/login", nil, nil)
	requireStatus(t, rec, http.StatusNotFound)
	requireBody(t, rec, invalidOrExpired)
	requireNoBody(t, rec, "<form")
}

func TestLoginGETUnknownIDMatchesNoIDBody(t *testing.T) {
	env := newTestEnv(t, nil, seedState("req-1"))
	rec := env.do(t, http.MethodGet, loginURL("nope"), nil, nil)
	requireStatus(t, rec, http.StatusNotFound)
	env2 := newTestEnv(t, nil, seedState("req-1"))
	rec2 := env2.do(t, http.MethodGet, "/t/acme/login", nil, nil)
	// The body renders through shell-auth, which carries the per-response CSP
	// nonce (032ed §10 — the error page is a branded page now), so the
	// comparison normalises it before asserting byte equality.
	if stripNonce(rec.Body.String()) != stripNonce(rec2.Body.String()) {
		t.Fatalf("unknown-id body differs from empty-id body (existence oracle)")
	}
}

// stripNonce blanks every CSP nonce attribute so two renders of the same page
// compare byte-for-byte (the nonce is deliberately fresh per response).
func stripNonce(body string) string {
	const attr = `nonce="`
	var b strings.Builder
	for {
		i := strings.Index(body, attr)
		if i < 0 {
			b.WriteString(body)
			return b.String()
		}
		b.WriteString(body[:i])
		b.WriteString(attr + `X"`)
		rest := body[i+len(attr):]
		j := strings.Index(rest, `"`)
		if j < 0 {
			return b.String()
		}
		body = rest[j+1:]
	}
}

func TestLoginGETExpiredRow(t *testing.T) {
	st := seedState("req-1")
	st.Expired = true
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireStatus(t, rec, http.StatusNotFound)
	requireBody(t, rec, invalidOrExpired)
}

// --- U4/U5: A1 and A2 render through the ui vocabulary ---------------------

func TestLoginGETIdentifierStepRendersA1(t *testing.T) {
	env := newTestEnv(t, nil, seedState("req-1"))
	rec := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec,
		`name="identifier"`,
		`autocomplete="username webauthn"`,
		`action="/t/acme/login?authRequestID=req-1"`,
		`<label class="a-label" for="identifier">`,
		`name="action" value="continue"`,
	)
	requireNoBody(t, rec, `name="password"`, `type="password"`)
	if got := strings.Count(rec.Body.String(), "<h1>"); got != 1 {
		t.Fatalf("<h1> count = %d, want exactly 1", got)
	}
}

func TestLoginGETCredentialStepRendersA2(t *testing.T) {
	st := seedState("req-1")
	st.Step = "credential"
	st.Identifier = "alice@acme.test"
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec,
		`type="password"`,
		`autocomplete="current-password"`,
		"alice@acme.test",
		"Not you?",
		`reenter=1`,
		`name="action" value="verify"`,
	)
}

// --- U6/U7: done and consent-step redirects --------------------------------

func TestLoginGETDoneRedirectsToCallback(t *testing.T) {
	st := seedState("req-1")
	st.Done = true
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireRedirect(t, rec, "https://op.test/authorize/callback?id=req-1")
}

func TestLoginGETConsentStepRedirectsToConsent(t *testing.T) {
	st := seedState("req-1")
	st.Step = "consent"
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireRedirect(t, rec, "/t/acme/consent?authRequestID=req-1")
}

// --- U20/U45: reenter=1 renders A1 without touching the row -----------------

func TestLoginGETReenterRendersA1FromCredential(t *testing.T) {
	st := seedState("req-1")
	st.Step = "credential"
	st.Identifier = "alice@acme.test"
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodGet, loginURL("req-1")+"&reenter=1", nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireNoBody(t, rec, `type="password"`)
	requireBody(t, rec, `name="identifier"`)
	if len(env.signin.updates) != 0 || len(env.signin.proofs) != 0 {
		t.Fatal("reenter=1 must not write the row (a GET never mutates)")
	}
	if got := env.signin.states["req-1"].Step; got != "credential" {
		t.Fatalf("step after reenter = %q, want credential (row untouched)", got)
	}
}

func TestLoginGETReenterRendersA1FromConsentStep(t *testing.T) {
	st := seedState("req-1")
	st.Step = "consent"
	st.Subject = "user-1"
	st.Identifier = "alice@acme.test"
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodGet, loginURL("req-1")+"&reenter=1", nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireNoBody(t, rec, `type="password"`)
	requireBody(t, rec, `name="identifier"`)
	if got := env.signin.states["req-1"].Step; got != "consent" {
		t.Fatalf("step after reenter = %q, want consent (row untouched)", got)
	}
	// The subsequent continue converges back to credential (no step guard).
	rec2 := env.do(t, http.MethodPost, loginURL("req-1"), map[string]string{
		"action": "continue", "identifier": "alice@acme.test",
	}, originOK)
	requireRedirect(t, rec2, "/t/acme/login?authRequestID=req-1")
	if got := env.signin.states["req-1"].Step; got != "credential" {
		t.Fatalf("step after continue from consent = %q, want credential", got)
	}
}

// --- U47: prompt=none read guard -------------------------------------------

func TestLoginGETPromptNoneRedirectsWithoutForm(t *testing.T) {
	st := seedState("req-1")
	st.Prompt = []string{"none"}
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireRedirect(t, rec, "https://op.test/authorize/callback?id=req-1")
	requireNoBody(t, rec, "<form")
	if len(env.signin.updates) != 0 {
		t.Fatal("prompt=none must not write the row")
	}
}

// --- U58: D21 deny-closed on non-password method ---------------------------

func TestLoginGETCredentialStepNonPasswordMethodIs404(t *testing.T) {
	for _, method := range []string{"", "passkey", "otp", "saml"} {
		st := seedState("req-1")
		st.Step = "credential"
		st.Method = method
		env := newTestEnv(t, nil, st)
		rec := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
		requireStatus(t, rec, http.StatusNotFound)
		requireNoBody(t, rec, `type="password"`)
	}
	// Positive control: method=password renders A2.
	st := seedState("req-1")
	st.Step = "credential"
	st.Method = "password"
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, `type="password"`)
}

// --- U60: load errors are split (C5) ---------------------------------------

func TestLoginGETLoadErrorIs500Not404Copy(t *testing.T) {
	env := newTestEnv(t, nil, seedState("req-1"))
	env.signin.loadErr = errStore
	rec := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireStatus(t, rec, http.StatusInternalServerError)
	requireNoBody(t, rec, invalidOrExpired)
}

func TestLoginGETNilStoreIs500(t *testing.T) {
	env := newTestEnv(t, func(d Deps) Deps { d.SignIn = nil; return d }, seedState("req-1"))
	rec := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireStatus(t, rec, http.StatusInternalServerError)
	requireNoBody(t, rec, invalidOrExpired)
	requireNoBody(t, rec, "<form")
}

// --- U56/U57: the error page is never a dead end / carries no input --------
// Amended by 032c §8 Q7 (option A): the exit link is live-request-aware —
// /login?authRequestID=<id> when a live id is in scope, omitted otherwise
// (bare /login answers 404, so a link there would loop).

func TestTerminalErrorUnknownIDHasNoExitLink(t *testing.T) {
	env := newTestEnv(t, nil, seedState("req-1"))
	rec := env.do(t, http.MethodGet, "/t/acme/login", nil, nil)
	requireStatus(t, rec, http.StatusNotFound)
	requireNoBody(t, rec, "Back to sign in")
	requireNoBody(t, rec, `href="/t/acme/login`)
}

func TestTerminalErrorLiveIDLinksBackToThatRequest(t *testing.T) {
	// A live id whose POST is rejected on origin (403) must link back to that
	// request's login step — the exit resolves to A1, not to a 404.
	st := seedState("req-1")
	st.Step = "credential"
	st.Method = "password"
	st.Identifier = "alice@acme.test"
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "verify", "password": "hunter2"}, nil)
	requireStatus(t, rec, http.StatusForbidden)
	requireBody(t, rec, `href="/t/acme/login?authRequestID=req-1">Back to sign in`)
}

func TestErrorPageCarriesNoRequestInput(t *testing.T) {
	// Amended by 032ed §11/§13 U20: `login_required` is A16, not A15 — the
	// banner and A16's own copy replace the query-supplied description
	// entirely, and the raw code never becomes the page's sentence.
	env := newTestEnv(t, nil, seedState("req-1"))
	rec := env.do(t, http.MethodGet, "/t/acme/error?error=login_required&error_description=Sign%20in%20first.", nil, nil)
	requireStatus(t, rec, http.StatusUnauthorized)
	requireBody(t, rec, "Your session has expired", "Sign in again to continue where you left off.")
	requireNoBody(t, rec, "Sign in first.", "login_required", "Back to sign in", "Back to sign-in")
}

// --- U18: no Clients seam ⇒ the attributable branch is unreachable -----------

func TestErrorPageNoExitLinkWithoutClientSeam(t *testing.T) {
	// 032ed §10: attribution needs a live row AND a resolvable client AND an
	// exact redirect_uri match. With no ClientReader wired the whole branch
	// collapses to the unattributable copy — deny-closed, never a guessed link,
	// and `error_description` dropped entirely.
	env := newTestEnv(t, nil, seedState("req-1"))
	rec := env.do(t, http.MethodGet,
		"/t/acme/error?error=access_denied&error_description=Denied.&authRequestID=req-1", nil, nil)
	requireStatus(t, rec, http.StatusBadRequest)
	requireBody(t, rec, "We couldn&#39;t complete that request.")
	requireNoBody(t, rec, "Return to", "Denied.", "Back to sign in", "access_denied")
}

// --- U54: /error never answers 200 -----------------------------------------

func TestErrorRouteExplicitStatuses(t *testing.T) {
	env := newTestEnv(t, nil, seedState("req-1"))
	cases := []struct {
		query string
		want  int
	}{
		{"?error=login_required", http.StatusUnauthorized},
		{"?error=access_denied", http.StatusBadRequest},
		{"", http.StatusBadRequest},
	}
	for _, c := range cases {
		rec := env.do(t, http.MethodGet, "/t/acme/error"+c.query, nil, nil)
		requireStatus(t, rec, c.want)
		requireBody(t, rec, "<html")
	}
}

// --- U55: buffered terminal errors (R11) -----------------------------------

func TestTerminalErrorBufferedOnRenderFailure(t *testing.T) {
	// 032ed §13 U22: the "nothing partial is ever written" proof is re-pointed
	// at libs/ui. An invalid branding value makes ui.BrandingFrom fail before a
	// single byte reaches the writer, so terminalError answers a clean 500 with
	// the constant body "error".
	env := newTestEnv(t, nil, seedState("req-1"))
	env.eff = tenantconfig.Effective{Policies: map[tenantconfig.Key]any{
		ui.KeyPrimaryColor: "not-a-colour",
	}}
	rec := env.do(t, http.MethodGet, loginURL("missing"), nil, nil)
	requireStatus(t, rec, http.StatusInternalServerError)
	if rec.Body.String() != "error\n" {
		t.Fatalf("body = %q, want %q", rec.Body.String(), "error\n")
	}
}

// --- U8–U10d: the origin defence (D6) --------------------------------------

func TestLoginPOSTNoOriginIs403AndRowUnchanged(t *testing.T) {
	st := seedState("req-1")
	st.Step = "credential"
	st.Identifier = "alice@acme.test"
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "verify", "password": "hunter2"}, nil)
	requireStatus(t, rec, http.StatusForbidden)
	if len(env.signin.updates) != 0 || len(env.signin.proofs) != 0 {
		t.Fatal("a rejected-origin POST must not write the row")
	}
	if env.signin.states["req-1"].Step != "credential" {
		t.Fatal("row step changed on a rejected-origin POST")
	}
}

func TestLoginPOSTBadOriginIs403(t *testing.T) {
	for _, origin := range []string{"https://evil.test", "null", "not-a-url"} {
		t.Run(origin, func(t *testing.T) {
			env := newTestEnv(t, nil, seedState("req-1"))
			rec := env.do(t, http.MethodPost, loginURL("req-1"),
				map[string]string{"action": "continue", "identifier": "alice@acme.test"},
				map[string]string{"Origin": origin})
			requireStatus(t, rec, http.StatusForbidden)
			if len(env.signin.updates) != 0 {
				t.Fatal("a rejected-origin POST must not write the row")
			}
		})
	}
}

func TestLoginPOSTSameOriginProceeds(t *testing.T) {
	env := newTestEnv(t, nil, seedState("req-1"))
	rec := env.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "continue", "identifier": "alice@acme.test"},
		map[string]string{"Origin": "https://app.test"})
	requireStatus(t, rec, http.StatusSeeOther)
}

func TestLoginPOSTPortMismatchIs403(t *testing.T) {
	env := newTestEnv(t, nil, seedState("req-1"))
	rec := env.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "continue", "identifier": "alice@acme.test"},
		map[string]string{"Origin": "https://app.test:8443"})
	requireStatus(t, rec, http.StatusForbidden)
}

func TestLoginPOSTRefererFallbackProceeds(t *testing.T) {
	env := newTestEnv(t, nil, seedState("req-1"))
	rec := env.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "continue", "identifier": "alice@acme.test"},
		map[string]string{"Referer": "https://app.test/login?authRequestID=req-1"})
	requireStatus(t, rec, http.StatusSeeOther)
}

func TestLoginPOSTSchemeNotCompared(t *testing.T) {
	env := newTestEnv(t, nil, seedState("req-1"))
	rec := env.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "continue", "identifier": "alice@acme.test"},
		map[string]string{"Origin": "http://app.test"})
	requireStatus(t, rec, http.StatusSeeOther)
}

// --- U11–U13: the identifier step -------------------------------------------

func TestLoginPOSTContinueEmptyIdentifier(t *testing.T) {
	env := newTestEnv(t, nil, seedState("req-1"))
	rec := env.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "continue", "identifier": "  "}, originOK)
	requireRedirect(t, rec, "/t/acme/login?authRequestID=req-1")

	st := env.signin.states["req-1"]
	if st.Step != "identifier" || st.LastError != "identifier_required" {
		t.Fatalf("row = step %q last_error %q, want identifier/identifier_required", st.Step, st.LastError)
	}
	// The re-GET renders the field error (D26).
	rec2 := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireStatus(t, rec2, http.StatusOK)
	requireBody(t, rec2, "Enter your email or username.", `id="identifier-error"`)
}

func TestLoginPOSTContinueOverlongIdentifier(t *testing.T) {
	long := strings.Repeat("a", 255)
	env := newTestEnv(t, nil, seedState("req-1"))
	rec := env.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "continue", "identifier": long}, originOK)
	requireRedirect(t, rec, "/t/acme/login?authRequestID=req-1")

	st := env.signin.states["req-1"]
	if st.Step != "identifier" || st.LastError != "identifier_invalid" {
		t.Fatalf("row = step %q last_error %q, want identifier/identifier_invalid", st.Step, st.LastError)
	}
	if st.Identifier != long {
		t.Fatal("the rejected value must be persisted so the field re-fills")
	}
	// The re-GET re-fills the value (D26: identifier_invalid copies on A1).
	rec2 := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireStatus(t, rec2, http.StatusOK)
	requireBody(t, rec2, "Enter a valid email address.")
}

func TestLoginPOSTContinueValid(t *testing.T) {
	env := newTestEnv(t, nil, seedState("req-1"))
	rec := env.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "continue", "identifier": " alice@acme.test "}, originOK)
	requireRedirect(t, rec, "/t/acme/login?authRequestID=req-1")

	st := env.signin.states["req-1"]
	if st.Step != "credential" || st.Method != "password" {
		t.Fatalf("row = step %q method %q, want credential/password", st.Step, st.Method)
	}
	if st.Attempts != 0 || st.LastError != "" {
		t.Fatalf("row = attempts %d last_error %q, want 0/empty", st.Attempts, st.LastError)
	}
	if st.Identifier != "alice@acme.test" {
		t.Fatalf("identifier = %q, want trimmed value", st.Identifier)
	}
	// The re-GET renders A2.
	rec2 := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireStatus(t, rec2, http.StatusOK)
	requireBody(t, rec2, `type="password"`, "alice@acme.test")
}

// --- U14–U16: the credential step (three branches, never two — D27) ---------

func TestLoginPOSTVerifyWrongPassword(t *testing.T) {
	st := seedState("req-1")
	st.Step = "credential"
	st.Identifier = "alice@acme.test"
	env := newTestEnv(t, nil, st)
	env.creds.err = directorycontract.ErrInvalidCredentials

	rec := env.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "verify", "password": "wrong"}, originOK)
	requireRedirect(t, rec, "/t/acme/login?authRequestID=req-1")

	row := env.signin.states["req-1"]
	if row.Attempts != 1 || row.LastError != "invalid_credentials" {
		t.Fatalf("row = attempts %d last_error %q, want 1/invalid_credentials", row.Attempts, row.LastError)
	}
	if row.Subject != "" || row.Step != "credential" || row.Done {
		t.Fatalf("row = subject %q step %q done %v; want unset/credential/false", row.Subject, row.Step, row.Done)
	}
	// The re-GET shows the generic A2 summary (never a control-level error).
	rec2 := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireStatus(t, rec2, http.StatusOK)
	requireBody(t, rec2, "a-form-summary", "Email or password is incorrect.")
	requireNoBody(t, rec2, `id="password-error"`)
}

func TestLoginPOSTVerifyCorrectPassword(t *testing.T) {
	st := seedState("req-1")
	st.Step = "credential"
	st.Identifier = "alice@acme.test"
	env := newTestEnv(t, nil, st)
	env.creds.subject = "user-7"

	rec := env.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "verify", "password": "hunter2"}, originOK)
	requireRedirect(t, rec, "/t/acme/consent?authRequestID=req-1")

	row := env.signin.states["req-1"]
	if row.Subject != "user-7" {
		t.Fatalf("subject = %q, want user-7", row.Subject)
	}
	if len(row.AMR) != 1 || row.AMR[0] != "pwd" || row.AAL != 1 {
		t.Fatalf("amr/aal = %v/%d, want [pwd]/1", row.AMR, row.AAL)
	}
	if row.AuthTime == nil || row.AuthTime.IsZero() {
		t.Fatal("auth_time must be set on the proof")
	}
	if row.Step != "consent" || row.Done {
		t.Fatalf("step/done = %q/%v, want consent/false", row.Step, row.Done)
	}
}

func TestLoginPOSTVerifyDirectoryOutageCountsNothing(t *testing.T) {
	st := seedState("req-1")
	st.Step = "credential"
	st.Identifier = "alice@acme.test"
	st.Attempts = 3
	st.LastError = "invalid_credentials"
	env := newTestEnv(t, nil, st)
	env.creds.err = errors.New("directory down")

	rec := env.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "verify", "password": "hunter2"}, originOK)
	requireStatus(t, rec, http.StatusInternalServerError)
	requireNoBody(t, rec, invalidOrExpired)

	row := env.signin.states["req-1"]
	if row.Attempts != 3 || row.LastError != "invalid_credentials" {
		t.Fatalf("row = attempts %d last_error %q; an outage must count nothing", row.Attempts, row.LastError)
	}
	if row.Subject != "" || row.Step != "credential" || row.Done {
		t.Fatal("an outage must never prove a factor or move the step")
	}
	if !strings.Contains(env.logs.String(), "credential verification failed") {
		t.Fatal("the directory failure must be logged")
	}
	// 034b §3.1 F8: the default branch is log-only — an infrastructure fault is
	// not an authentication failure, so no authn.login.failed row is attempted.
	if len(env.signin.failures) != 0 || len(env.signin.records) != 0 {
		t.Fatalf("F8 default branch wrote login rows: %+v / %+v", env.signin.failures, env.signin.records)
	}
}

// --- U17: the limiter answers 429 directly and writes nothing ---------------

func TestLoginPOSTVerifyLimiterBlocksTheEleventhAttempt(t *testing.T) {
	st := seedState("req-1")
	st.Step = "credential"
	st.Identifier = "alice@acme.test"
	env := newTestEnv(t, func(d Deps) Deps {
		d.LoginLimiter = ratelimit.NewRateLimiter(loginRateLimit, loginRateWindow)
		return d
	}, st)
	env.creds.err = directorycontract.ErrInvalidCredentials

	form := map[string]string{"action": "verify", "password": "wrong"}
	for i := 0; i < loginRateLimit; i++ {
		rec := env.do(t, http.MethodPost, loginURL("req-1"), form, originOK)
		requireStatus(t, rec, http.StatusSeeOther)
	}
	row := env.signin.states["req-1"]
	before := *row

	rec := env.do(t, http.MethodPost, loginURL("req-1"), form, originOK)
	requireStatus(t, rec, http.StatusTooManyRequests)
	if got := rec.Header().Get("Retry-After"); got != loginRetryAfter {
		t.Fatalf("Retry-After = %q, want %q", got, loginRetryAfter)
	}
	after := *env.signin.states["req-1"]
	if after.Attempts != before.Attempts || after.LastError != before.LastError || after.Step != before.Step {
		t.Fatalf("the 429 must write nothing: %+v → %+v", before, after)
	}
}

func TestLoginPOSTVerifyLimiterWindowExpires(t *testing.T) {
	st := seedState("req-1")
	st.Step = "credential"
	st.Identifier = "alice@acme.test"
	env := newTestEnv(t, func(d Deps) Deps {
		// A window the test can outlive: nothing stale may persist past it.
		d.LoginLimiter = ratelimit.NewRateLimiter(loginRateLimit, 20*time.Millisecond)
		return d
	}, st)
	env.creds.err = directorycontract.ErrInvalidCredentials

	form := map[string]string{"action": "verify", "password": "wrong"}
	for i := 0; i < loginRateLimit+1; i++ {
		env.do(t, http.MethodPost, loginURL("req-1"), form, originOK)
	}
	if got := env.signin.states["req-1"].Attempts; got != loginRateLimit {
		t.Fatalf("attempts inside the window = %d, want %d", got, loginRateLimit)
	}
	time.Sleep(40 * time.Millisecond)
	// The next attempt in a later window proceeds normally (nothing stale).
	env.creds.err = nil
	rec := env.do(t, http.MethodPost, loginURL("req-1"), form, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
}

// --- U18/U19: the limiter key -----------------------------------------------

func TestLoginKeyIncludesTenantAndIsHashed(t *testing.T) {
	a := loginKey("tenant-1", "alice@acme.test")
	b := loginKey("tenant-2", "alice@acme.test")
	if a == b {
		t.Fatal("the limiter key must include the tenant")
	}
	if got := loginKey("tenant-1", " ALICE@acme.test "); got != a {
		t.Fatal("the key must be case- and space-insensitive")
	}
	if len(a) != 32 {
		t.Fatalf("key length = %d, want 32 hex chars", len(a))
	}
	if _, err := hex.DecodeString(a); err != nil {
		t.Fatalf("key is not hex: %v", err)
	}
	if a == "alice@acme.test" {
		t.Fatal("the key must never be the raw identifier")
	}
}

// --- U37: no error copy ever echoes the submitted identifier ----------------

func TestErrorCopyNeverEchoesIdentifier(t *testing.T) {
	const submitted = "alice@acme.test"
	for code, msg := range a1ErrorCodes {
		if strings.Contains(msg, submitted) {
			t.Errorf("a1[%s] echoes the identifier: %q", code, msg)
		}
		if strings.Contains(strings.ToLower(msg), "unknown user") {
			t.Errorf("a1[%s] leaks existence: %q", code, msg)
		}
	}
	for code, msg := range a2ErrorCodes {
		if strings.Contains(msg, submitted) {
			t.Errorf("a2[%s] echoes the identifier: %q", code, msg)
		}
		if strings.Contains(strings.ToLower(msg), "unknown user") {
			t.Errorf("a2[%s] leaks existence: %q", code, msg)
		}
	}
}

// --- U41–U43: the auth-shell cross-links (D14) ------------------------------

func TestAccountRedirectCarriesNoNext(t *testing.T) {
	env := newTestEnv(t, nil, seedState("req-1"))
	rec := env.do(t, http.MethodGet, "/t/acme/account", nil, nil)
	requireStatus(t, rec, http.StatusFound)
	loc := rec.Header().Get("Location")
	if strings.Contains(loc, "next=") {
		t.Fatalf("Location %q must carry no next= (open-redirect surface closed)", loc)
	}
}

func TestPromptHas(t *testing.T) {
	if !promptHas([]string{"consent", "login"}, "consent") {
		t.Error("promptHas(consent login, consent) = false, want true")
	}
	if promptHas(nil, "consent") {
		t.Error("promptHas(empty, consent) = true, want false")
	}
}

// --- U46: a stale tab follows the row (D24/D29) -----------------------------

func TestLoginPOSTVerifyOnIdentifierStepFollowsRow(t *testing.T) {
	st := seedState("req-1")
	st.Step = "identifier"
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "verify", "password": "hunter2"}, originOK)
	requireRedirect(t, rec, "/t/acme/login?authRequestID=req-1")
	if len(env.signin.updates) != 0 || len(env.signin.proofs) != 0 {
		t.Fatal("a stale-tab verify must not write the row")
	}
	if env.creds.calls != 0 {
		t.Fatal("a stale-tab verify must never reach the directory")
	}
}

func TestConsentPOSTAllowOnDoneRowFollowsCallback(t *testing.T) {
	st := seedState("req-1")
	st.Step = "consent"
	st.Subject = "user-1"
	st.Done = true
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodPost, consentURL("req-1"),
		map[string]string{"action": "allow"}, originOK)
	requireRedirect(t, rec, "https://op.test/authorize/callback?id=req-1")
}

// --- U48: the error copy is per-step (D26) ----------------------------------

func TestA2SummaryOnlyForInvalidCredentials(t *testing.T) {
	base := seedState("req-1")
	base.Step = "credential"
	base.Identifier = "alice@acme.test"

	st := base
	st.LastError = "invalid_credentials"
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireBody(t, rec, "a-form-summary", "Email or password is incorrect.")

	// The same code on A1 renders no summary at all.
	st1 := base
	st1.Step = "identifier"
	st1.LastError = "invalid_credentials"
	env1 := newTestEnv(t, nil, st1)
	rec1 := env1.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireNoBody(t, rec1, "a-form-summary")

	// identifier_invalid on A2 renders no field error (A2 never sets one).
	st2 := base
	st2.LastError = "identifier_invalid"
	env2 := newTestEnv(t, nil, st2)
	rec2 := env2.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireNoBody(t, rec2, "Enter a valid email address.", `id="password-error"`, "a-form-summary")
}

// --- U50: the password value is never pre-filled ----------------------------

func TestA2PasswordValueNeverFilled(t *testing.T) {
	st := seedState("req-1")
	st.Step = "credential"
	st.Identifier = "alice@acme.test"
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodGet, loginURL("req-1"), nil, nil)
	requireBody(t, rec, `type="password" value=""`)
	requireNoBody(t, rec, `type="password" value="x`)
}

// --- U59: a write-time not-found is not a 500 (C4) --------------------------

func TestWriteTimeNotFoundIsCallbackRedirect(t *testing.T) {
	// continue: the row vanished between the load and the write.
	env := newTestEnv(t, nil, seedState("req-1"))
	env.signin.updateErr = opstorage.ErrAuthRequestNotFound
	rec := env.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "continue", "identifier": "alice@acme.test"}, originOK)
	requireRedirect(t, rec, "https://op.test/authorize/callback?id=req-1")
	requireNoBody(t, rec, invalidOrExpired)

	// verify success: SetSignInProof misses.
	st := seedState("req-1")
	st.Step = "credential"
	st.Identifier = "alice@acme.test"
	env2 := newTestEnv(t, nil, st)
	env2.signin.proofErr = opstorage.ErrAuthRequestNotFound
	rec2 := env2.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "verify", "password": "hunter2"}, originOK)
	requireRedirect(t, rec2, "https://op.test/authorize/callback?id=req-1")

	// verify failure: the attempts write misses (034b F1 — FailSignInAttempt,
	// not UpdateSignIn).
	env3 := newTestEnv(t, nil, st)
	env3.creds.err = directorycontract.ErrInvalidCredentials
	env3.signin.failErr = opstorage.ErrAuthRequestNotFound
	rec3 := env3.do(t, http.MethodPost, loginURL("req-1"),
		map[string]string{"action": "verify", "password": "wrong"}, originOK)
	requireRedirect(t, rec3, "https://op.test/authorize/callback?id=req-1")
}

// --- U62: a nil Grants seam is deny-closed (N4) -----------------------------

func TestNeedsConsentNilGrantsIsDenyClosed(t *testing.T) {
	h := &handler{deps: Deps{Log: testLogger()}}
	req := httptest.NewRequest(http.MethodGet, "/t/acme/consent", nil)
	st := seedState("req-1")
	st.Subject = "user-1"
	if !h.needsConsent(req, st) {
		t.Fatal("a nil Grants seam must always ask for consent")
	}
	// Control: a covering grant means no consent page.
	h2 := &handler{deps: Deps{Log: testLogger(), Grants: &fakeGrants{covers: true}}}
	if h2.needsConsent(req, st) {
		t.Fatal("a covering grant must not ask for consent")
	}
	// prompt=consent always asks, even with a covering grant.
	h3 := &handler{deps: Deps{Log: testLogger(), Grants: &fakeGrants{covers: true}}}
	st.Prompt = []string{"consent"}
	if !h3.needsConsent(req, st) {
		t.Fatal("prompt=consent must always ask")
	}
}
