//go:build integration

package webauthn

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/descope/virtualwebauthn"
	"github.com/google/uuid"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// 026c §8: handler/ceremony proofs driven with an in-process virtual authenticator
// (descope/virtualwebauthn) against the real Handler + PasskeyStore.

const (
	testRPID   = "id.example.com"
	testOrigin = "https://id.example.com"
)

// fixedSessions is a SessionResolver whose result the test controls (026c §8.1 #1).
type fixedSessions struct {
	subject  string
	authTime time.Time
	ok       bool
}

func (f *fixedSessions) Resolve(context.Context, *http.Request) (string, time.Time, bool) {
	return f.subject, f.authTime, f.ok
}

// recordingAuthorizer captures the session-completion seam call (026c §7.3 step 5).
// calls counts invocations so 034b §4 I5 can prove the funnel fired exactly once.
type recordingAuthorizer struct {
	called        bool
	calls         int
	authRequestID string
	subject       string
	amr           []string
	acr           string
	aal           int
	err           error
}

func (a *recordingAuthorizer) SetAuthRequestAuthorized(_ context.Context, _ tenancy.Tenant, id, subject string, amr []string, acr string, aal int, _ time.Time, _ session.SessionInput) (session.Session, error) {
	a.calls++
	a.called, a.authRequestID, a.subject, a.amr, a.acr, a.aal = true, id, subject, amr, acr, aal
	if a.err != nil {
		return session.Session{}, a.err
	}
	return session.Session{ID: "sess-" + id, Subject: subject}, nil
}

// fixedRequests is an AuthRequestChecker over a fixed set of live ids (026c §8.1
// #4). Unknown ids are not pending (deny-closed), mirroring opstorage.
type fixedRequests struct {
	live   map[string]bool
	always bool
	err    error
}

func (f *fixedRequests) IsPending(_ context.Context, _ tenancy.Tenant, id string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	if f.always {
		return id != "", nil
	}
	return f.live[id], nil
}

type ceremonyEnv struct {
	*waEnv
	handler  *Handler
	sessions *fixedSessions
	requests *fixedRequests
	authz    *recordingAuthorizer
	scope    Scope
}

func newCeremonyEnv(t *testing.T) *ceremonyEnv {
	return newCeremonyEnvWithPolicy(t, nil)
}

// newCeremonyEnvWithPolicy builds the env with extra policy overrides on top of
// the shipped defaults.
func newCeremonyEnvWithPolicy(t *testing.T, extra map[tenantconfig.Key]any) *ceremonyEnv {
	t.Helper()
	base := newWAEnv(t)
	deriver, err := NewDeriver("path", testOrigin, testRPID, true)
	if err != nil {
		t.Fatalf("NewDeriver: %v", err)
	}
	sc, err := deriver.Derive("acme")
	if err != nil {
		t.Fatalf("Derive: %v", err)
	}
	sessions := &fixedSessions{subject: "alice", authTime: time.Now(), ok: true}
	// §8.1 #4: any non-empty id is treated as a live pending request unless a
	// test narrows the set; the binding itself is proven by the ceremony row, not
	// the id string.
	requests := &fixedRequests{always: true}
	authz := &recordingAuthorizer{}
	policies := map[tenantconfig.Key]any{
		KeyResidentKey:      "required",
		KeyRecentAuthWindow: 10 * time.Minute,
		KeyAllowListLogin:   true,
	}
	for k, v := range extra {
		policies[k] = v
	}
	h := NewHandler(Deps{
		Deriver:    deriver,
		Manager:    NewManager(),
		Store:      base.store,
		Authorizer: authz,
		Sessions:   sessions,
		Requests:   requests,
		Effective: func(context.Context) (tenantconfig.Effective, bool) {
			return tenantconfig.Effective{Policies: policies}, true
		},
	})
	return &ceremonyEnv{waEnv: base, handler: h, sessions: sessions, requests: requests, authz: authz, scope: sc}
}

// do drives one request through the handler with the tenant + slug context the
// mount middleware would seed (026c §7.6).
func (e *ceremonyEnv) do(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	ctx := issuer.WithTenant(req.Context(), e.tenant, "acme")
	req = req.WithContext(ctx)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func (e *ceremonyEnv) rp() virtualwebauthn.RelyingParty {
	return virtualwebauthn.RelyingParty{Name: e.scope.Name, ID: e.scope.RPID, Origin: e.scope.Origin}
}

// credentialIDs lists the caller's stored credentials through the handler.
func (e *ceremonyEnv) credentialIDs(t *testing.T) []string {
	t.Helper()
	rec := e.do(t, http.MethodGet, "/webauthn/credentials", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("credentials list = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Credentials []struct {
			ID string `json:"ID"`
		} `json:"credentials"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode credentials: %v", err)
	}
	ids := make([]string, 0, len(body.Credentials))
	for _, c := range body.Credentials {
		ids = append(ids, c.ID)
	}
	return ids
}

var _ = uuid.NewString

// register drives a full registration ceremony through the handler and returns
// the authenticator + credential for a subsequent login.
func (e *ceremonyEnv) register(t *testing.T, auth *virtualwebauthn.Authenticator, cred virtualwebauthn.Credential) {
	t.Helper()
	rec := e.do(t, http.MethodPost, "/webauthn/registration/begin", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("registration/begin = %d: %s", rec.Code, rec.Body.String())
	}
	opts, err := virtualwebauthn.ParseAttestationOptions(rec.Body.String())
	if err != nil {
		t.Fatalf("ParseAttestationOptions: %v", err)
	}
	// ParseAttestationOptions already base64url-decodes the server-issued handle;
	// the authenticator must echo it so SubjectByHandle resolves on login.
	auth.Options.UserHandle = []byte(opts.UserID)
	resp := virtualwebauthn.CreateAttestationResponse(e.rp(), *auth, cred, *opts)
	rec = e.do(t, http.MethodPost, "/webauthn/registration/finish", resp)
	if rec.Code != http.StatusOK {
		t.Fatalf("registration/finish = %d: %s", rec.Code, rec.Body.String())
	}
	auth.AddCredential(cred)
}

// login runs a full assertion ceremony through the handler.
func (e *ceremonyEnv) login(t *testing.T, auth *virtualwebauthn.Authenticator, cred virtualwebauthn.Credential, beginBody, finishQuery string) *httptest.ResponseRecorder {
	t.Helper()
	rec := e.do(t, http.MethodPost, "/webauthn/login/begin", beginBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("login/begin = %d: %s", rec.Code, rec.Body.String())
	}
	opts, err := virtualwebauthn.ParseAssertionOptions(rec.Body.String())
	if err != nil {
		t.Fatalf("ParseAssertionOptions: %v", err)
	}
	// A real browser omits userHandle for non-discoverable (allow-list)
	// assertions; virtualwebauthn always emits it, which ValidateLogin would
	// compare raw against the stored handle. Blank it for the allow-list path.
	if len(opts.AllowCredentials) > 0 {
		auth.Options.UserHandle = nil
	}
	resp := virtualwebauthn.CreateAssertionResponse(e.rp(), *auth, cred, *opts)
	return e.do(t, http.MethodPost, "/webauthn/login/finish"+finishQuery, resp)
}

// newPlatformAuthenticator returns a default internal authenticator; the
// register helper sets its user handle from the server-issued options.
func newPlatformAuthenticator() *virtualwebauthn.Authenticator {
	auth := virtualwebauthn.NewAuthenticatorWithOptions(virtualwebauthn.AuthenticatorOptions{
		Transports: []virtualwebauthn.Transport{virtualwebauthn.TransportInternal},
	})
	return &auth
}

// 026c §8 #1/#14/#15: enroll → discoverable login round-trip; the session is
// completed with AAL from verified UV (2), amr [webauthn, hwk] and acr aal2.
func TestCeremonyDiscoverableRoundTrip(t *testing.T) {
	e := newCeremonyEnv(t)
	auth := newPlatformAuthenticator()
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	e.register(t, auth, cred)

	rec := e.login(t, auth, cred, `{"auth_request_id":"req-1"}`, "?auth_request_id=req-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("login/finish = %d: %s", rec.Code, rec.Body.String())
	}
	if !e.authz.called {
		t.Fatal("authorizer not called: session not completed")
	}
	if e.authz.subject != "alice" {
		t.Errorf("subject = %q, want alice", e.authz.subject)
	}
	if e.authz.aal != 2 {
		t.Errorf("aal = %d, want 2 (UV-verified)", e.authz.aal)
	}
	if e.authz.acr != acrAAL2 {
		t.Errorf("acr = %q, want %q", e.authz.acr, acrAAL2)
	}
	if strings.Join(e.authz.amr, ",") != "webauthn,hwk" {
		t.Errorf("amr = %v, want [webauthn hwk]", e.authz.amr)
	}
	// §8.1 #4: the bound id comes from the ceremony, not the client.
	if e.authz.authRequestID != "req-1" {
		t.Errorf("authRequestID = %q, want req-1 (ceremony-bound)", e.authz.authRequestID)
	}
	// 034b §4 I5 (passkey leg): the ceremony completed through the ONE funnel
	// seam exactly once. The harness's recording seam stands in for opstorage
	// here, so the authn.v1.login.succeeded ROW is proven on the password,
	// stub and SAML legs (which run the real store); the acr pair values are
	// proven at this seam by this test (aal2) and TestCeremonyUPOnlyAAL1 (aal1).
	if e.authz.calls != 1 {
		t.Errorf("authorizer calls = %d, want exactly 1 (one funnel row per session)", e.authz.calls)
	}
}

// 026c §8.1 #4: begin with an id that is not a live pending request for the
// tenant ⇒ 400 (deny-closed), so a ceremony can never be bound to a bogus id.
func TestCeremonyBeginRejectsNonPendingRequest(t *testing.T) {
	e := newCeremonyEnv(t)
	e.requests.always = false
	e.requests.live = map[string]bool{"req-live": true}

	if rec := e.do(t, http.MethodPost, "/webauthn/login/begin", `{"auth_request_id":"req-bogus"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("begin with non-pending id = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(t, http.MethodPost, "/webauthn/login/begin", `{"auth_request_id":"req-live"}`); rec.Code != http.StatusOK {
		t.Fatalf("begin with live id = %d, want 200: %s", rec.Code, rec.Body.String())
	}
}

// 026c §8.1 #4: the auth-request id a finish uses is the ceremony's, never the
// client's — a ceremony begun for req-bound completes req-bound even when the
// client supplies a different id at finish.
func TestCeremonyFinishIgnoresClientAuthRequestID(t *testing.T) {
	e := newCeremonyEnv(t)
	auth := newPlatformAuthenticator()
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	e.register(t, auth, cred)

	rec := e.login(t, auth, cred, `{"auth_request_id":"req-bound"}`, "?auth_request_id=req-attacker")
	if rec.Code != http.StatusOK {
		t.Fatalf("finish = %d: %s", rec.Code, rec.Body.String())
	}
	if e.authz.authRequestID != "req-bound" {
		t.Errorf("completed authRequestID = %q, want req-bound (client id must be ignored)", e.authz.authRequestID)
	}
}

// 026c §8.1 #4: a ceremony with no bound id (empty) cannot complete.
func TestCeremonyFinishRejectsUnboundCeremony(t *testing.T) {
	e := newCeremonyEnv(t)
	auth := newPlatformAuthenticator()
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	e.register(t, auth, cred)

	// A ceremony stored directly with an empty auth_request_id (registration-style
	// binding) must be rejected at finish.
	sc := e.scope
	web, err := e.handler.deps.Manager.For(sc, tenantconfig.Effective{})
	if err != nil {
		t.Fatalf("manager.For: %v", err)
	}
	handle, err := e.store.EnsureUserHandle(context.Background(), e.tenant, sc.RPID, "alice")
	if err != nil {
		t.Fatalf("EnsureUserHandle: %v", err)
	}
	creds, err := e.store.CredentialsForSubject(context.Background(), e.tenant, sc.RPID, "alice")
	if err != nil {
		t.Fatalf("CredentialsForSubject: %v", err)
	}
	user := &waUser{handle: handle, name: "alice", displayName: "alice", creds: credValues(creds)}
	assertion, sd, err := web.BeginLogin(user)
	if err != nil {
		t.Fatalf("BeginLogin: %v", err)
	}
	if _, err := e.store.PutCeremony(context.Background(), e.tenant, Ceremony{
		RPID:        sc.RPID,
		Subject:     "alice",
		Kind:        ceremonyAuthentication,
		Challenge:   []byte(assertion.Response.Challenge),
		SessionData: mustJSON(sd),
		// AuthRequestID intentionally empty.
	}); err != nil {
		t.Fatalf("PutCeremony: %v", err)
	}
	allowed := make([]string, 0, len(creds))
	for _, c := range creds {
		allowed = append(allowed, base64.RawURLEncoding.EncodeToString(c.ID))
	}
	opts := virtualwebauthn.AssertionOptions{
		Challenge:        []byte(assertion.Response.Challenge),
		RelyingPartyID:   sc.RPID,
		AllowCredentials: allowed,
	}
	resp := virtualwebauthn.CreateAssertionResponse(e.rp(), *auth, cred, opts)
	if rec := e.do(t, http.MethodPost, "/webauthn/login/finish", resp); rec.Code != http.StatusBadRequest {
		t.Fatalf("unbound ceremony finish = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if e.authz.called {
		t.Fatal("authorizer called for an unbound ceremony")
	}
}

// 026c §8 #2: allow-list login (subject known) completes the same way.
func TestCeremonyAllowListLogin(t *testing.T) {
	e := newCeremonyEnv(t)
	auth := newPlatformAuthenticator()
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	e.register(t, auth, cred)

	rec := e.login(t, auth, cred, `{"auth_request_id":"req-2","subject":"alice"}`, "?auth_request_id=req-2")
	if rec.Code != http.StatusOK {
		t.Fatalf("login/finish = %d: %s", rec.Code, rec.Body.String())
	}
	if e.authz.subject != "alice" || e.authz.aal != 2 {
		t.Errorf("completion = subject=%q aal=%d, want alice/2", e.authz.subject, e.authz.aal)
	}
}

// 026c §8 #3: UP-only (UV=false) ⇒ AAL1 and acr aal1.
func TestCeremonyUPOnlyAAL1(t *testing.T) {
	e := newCeremonyEnvWithPolicy(t, map[tenantconfig.Key]any{KeyPasskeyUV: "preferred"})
	auth := virtualwebauthn.NewAuthenticatorWithOptions(virtualwebauthn.AuthenticatorOptions{
		UserNotVerified: true,
	})
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	e.register(t, &auth, cred)

	rec := e.login(t, &auth, cred, `{"auth_request_id":"req-3"}`, "?auth_request_id=req-3")
	if rec.Code != http.StatusOK {
		t.Fatalf("login/finish = %d: %s", rec.Code, rec.Body.String())
	}
	if e.authz.aal != 1 {
		t.Errorf("aal = %d, want 1 (UP-only)", e.authz.aal)
	}
	if e.authz.acr != acrAAL1 {
		t.Errorf("acr = %q, want %q", e.authz.acr, acrAAL1)
	}
}

// 026c §8 #6: challenge replay ⇒ the second finish fails (single-use ceremony).
func TestCeremonyChallengeReplay(t *testing.T) {
	e := newCeremonyEnv(t)
	auth := newPlatformAuthenticator()
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	e.register(t, auth, cred)

	rec := e.do(t, http.MethodPost, "/webauthn/login/begin", `{"auth_request_id":"req-6"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("login/begin = %d: %s", rec.Code, rec.Body.String())
	}
	opts, _ := virtualwebauthn.ParseAssertionOptions(rec.Body.String())
	resp := virtualwebauthn.CreateAssertionResponse(e.rp(), *auth, cred, *opts)

	if rec := e.do(t, http.MethodPost, "/webauthn/login/finish?auth_request_id=req-6", resp); rec.Code != http.StatusOK {
		t.Fatalf("first finish = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(t, http.MethodPost, "/webauthn/login/finish?auth_request_id=req-6", resp); rec.Code == http.StatusOK {
		t.Fatal("replayed challenge accepted; want rejection")
	}
}

// 026c §8 #11: removing the last credential reports remaining==0.
func TestCeremonyRemoveLastCredential(t *testing.T) {
	e := newCeremonyEnv(t)
	auth := newPlatformAuthenticator()
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	e.register(t, auth, cred)

	ids := e.credentialIDs(t)
	if len(ids) != 1 {
		t.Fatalf("got %d credentials, want 1", len(ids))
	}
	rec := e.do(t, http.MethodDelete, "/webauthn/credentials/"+ids[0], "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete = %d: %s", rec.Code, rec.Body.String())
	}
	var removed struct {
		Remaining int `json:"remaining"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &removed)
	if removed.Remaining != 0 {
		t.Errorf("remaining = %d, want 0", removed.Remaining)
	}
}

// 026c §8 #16: recent-auth gate — a stale session cannot enrol, and the response
// is the deny-closed reauth_required.
func TestCeremonyRecentAuthGate(t *testing.T) {
	e := newCeremonyEnv(t)
	e.sessions.authTime = time.Now().Add(-1 * time.Hour) // outside the 10m window
	rec := e.do(t, http.MethodPost, "/webauthn/registration/begin", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("stale-session begin = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	var errBody struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &errBody)
	if errBody.Error != "reauth_required" {
		t.Errorf("error = %q, want reauth_required", errBody.Error)
	}
}

// 026c §8 #16 (removal): the recent-auth gate also guards credential removal.
func TestCeremonyRecentAuthGateRemoval(t *testing.T) {
	e := newCeremonyEnv(t)
	auth := newPlatformAuthenticator()
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	e.register(t, auth, cred)
	e.sessions.authTime = time.Now().Add(-1 * time.Hour)
	rec := e.do(t, http.MethodDelete, "/webauthn/credentials/"+uuid.NewString(), "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("stale-session delete = %d, want 401: %s", rec.Code, rec.Body.String())
	}
}

// 026c §8 #8/#13: deny-closed — no seeded tenant context never reaches a flow,
// and an unknown subject is indistinguishable from a known one.
func TestCeremonyDenyClosedNoTenant(t *testing.T) {
	e := newCeremonyEnv(t)
	req := httptest.NewRequest(http.MethodPost, "/webauthn/registration/begin", strings.NewReader(""))
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req) // no issuer.WithTenant
	if rec.Code != http.StatusNotFound {
		t.Fatalf("no-tenant begin = %d, want 404", rec.Code)
	}
}

func TestCeremonyAntiOracleUnknownSubject(t *testing.T) {
	e := newCeremonyEnv(t)
	auth := newPlatformAuthenticator()
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	e.register(t, auth, cred)

	known := e.do(t, http.MethodPost, "/webauthn/login/begin", `{"auth_request_id":"r","subject":"alice"}`)
	unknown := e.do(t, http.MethodPost, "/webauthn/login/begin", `{"auth_request_id":"r","subject":"nobody"}`)
	if known.Code != unknown.Code {
		t.Errorf("status differs: known=%d unknown=%d", known.Code, unknown.Code)
	}
	if known.Code != http.StatusOK {
		t.Fatalf("known subject begin = %d: %s", known.Code, known.Body.String())
	}
	// Anti-oracle (026c §8 #8): the publicKey envelope must be structurally
	// identical — in particular both must carry a non-empty allowCredentials.
	assertSameEnvelope(t, known.Body.Bytes(), unknown.Body.Bytes())
}

// assertSameEnvelope checks that two login/begin responses expose the same set of
// publicKey keys and that allowCredentials is present and non-empty in both.
func assertSameEnvelope(t *testing.T, known, unknown []byte) {
	t.Helper()
	decode := func(b []byte) map[string]json.RawMessage {
		var outer struct {
			PublicKey map[string]json.RawMessage `json:"publicKey"`
		}
		if err := json.Unmarshal(b, &outer); err != nil {
			t.Fatalf("decode begin response: %v", err)
		}
		return outer.PublicKey
	}
	kp, up := decode(known), decode(unknown)
	if len(kp) != len(up) {
		t.Fatalf("publicKey key sets differ: known=%d keys, unknown=%d keys", len(kp), len(up))
	}
	for k := range kp {
		if _, ok := up[k]; !ok {
			t.Errorf("unknown response missing key %q present in known response", k)
		}
	}
	for _, m := range []struct {
		name string
		pk   map[string]json.RawMessage
	}{{"known", kp}, {"unknown", up}} {
		raw, ok := m.pk["allowCredentials"]
		if !ok {
			t.Errorf("%s response has no allowCredentials (shape leaks subject existence)", m.name)
			continue
		}
		var list []json.RawMessage
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Errorf("%s allowCredentials not a list: %v", m.name, err)
			continue
		}
		if len(list) == 0 {
			t.Errorf("%s allowCredentials is empty (shape leaks subject existence)", m.name)
		}
	}
}

// 026c §8 #4: a credential registered in tenant A cannot complete a ceremony in
// tenant B (different tenant id ⇒ no credential, no session).
func TestCeremonyTenantIsolation(t *testing.T) {
	a := newCeremonyEnv(t)
	auth := newPlatformAuthenticator()
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	a.register(t, auth, cred)

	b := newCeremonyEnv(t)
	rec := b.do(t, http.MethodPost, "/webauthn/login/begin", `{"auth_request_id":"req-b"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("tenant B login/begin = %d: %s", rec.Code, rec.Body.String())
	}
	opts, _ := virtualwebauthn.ParseAssertionOptions(rec.Body.String())
	resp := virtualwebauthn.CreateAssertionResponse(a.rp(), *auth, cred, *opts)
	if rec := b.do(t, http.MethodPost, "/webauthn/login/finish?auth_request_id=req-b", resp); rec.Code == http.StatusOK {
		t.Fatal("cross-tenant assertion accepted; want rejection")
	}
	if b.authz.called {
		t.Fatal("tenant B completed a session for tenant A's credential")
	}
}

// 026c §8 #9: a non-increasing sign count signals a clone but never blocks.
func TestCeremonySignCountSignal(t *testing.T) {
	e := newCeremonyEnv(t)
	auth := newPlatformAuthenticator()
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	e.register(t, auth, cred)

	rec := e.login(t, auth, cred, `{"auth_request_id":"req-9"}`, "?auth_request_id=req-9")
	if rec.Code != http.StatusOK {
		t.Fatalf("login/finish = %d: %s", rec.Code, rec.Body.String())
	}
	// The virtual authenticator keeps a static counter; the login still completes
	// (a clone signal must never block a legitimate login).
	if !e.authz.called {
		t.Fatal("login with a static counter was not completed (must never block)")
	}
}

// 034b §4 I4 (F5): a login assertion that does not verify leaves exactly one
// authn.webauthn.authentication_failed audit row (entity = ceremony id,
// reason verification_failed) and never reaches the funnel seam.
func TestCeremonyLoginVerificationFailedAudited(t *testing.T) {
	e := newCeremonyEnv(t)
	auth := newPlatformAuthenticator()
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	e.register(t, auth, cred)

	rec := e.do(t, http.MethodPost, "/webauthn/login/begin", `{"auth_request_id":"req-f5"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("login/begin = %d: %s", rec.Code, rec.Body.String())
	}
	opts, err := virtualwebauthn.ParseAssertionOptions(rec.Body.String())
	if err != nil {
		t.Fatalf("parse assertion options: %v", err)
	}
	// Same credential id, DIFFERENT key material: the signature can never
	// verify against the stored public key.
	rogue := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	rogue.ID = cred.ID
	resp := virtualwebauthn.CreateAssertionResponse(e.rp(), *auth, rogue, *opts)

	rec = e.do(t, http.MethodPost, "/webauthn/login/finish?auth_request_id=req-f5", resp)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("rogue finish = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if e.authz.called {
		t.Fatal("the funnel seam must never complete a failed assertion")
	}

	// The F5 row: exactly one, reason verification_failed.
	var n int
	if err := e.owner.QueryRow(context.Background(),
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.webauthn.authentication_failed'`,
		e.tenant.ID).Scan(&n); err != nil {
		t.Fatalf("count authentication_failed: %v", err)
	}
	if n != 1 {
		t.Fatalf("authentication_failed rows = %d, want 1", n)
	}
	var reason string
	if err := e.owner.QueryRow(context.Background(),
		`SELECT payload->>'reason' FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.webauthn.authentication_failed'`,
		e.tenant.ID).Scan(&reason); err != nil {
		t.Fatalf("read reason: %v", err)
	}
	if reason != "verification_failed" {
		t.Errorf("reason = %q, want verification_failed", reason)
	}
}
