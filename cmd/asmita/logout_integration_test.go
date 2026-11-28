//go:build integration

package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/modules/authn"
)

// D023c §8 #10/#11: the RP-initiated logout flow and the back-channel logout
// fan-out, driven end-to-end over the real composition (gateway + engine +
// opstorage + provider fan-out).

type oidcTokens struct {
	AccessToken  string `json:"access_token"`
	IDToken      string `json:"id_token"`
	RefreshToken string `json:"refresh_token"`
}

func decodeTokens(t *testing.T, rec *httptest.ResponseRecorder) oidcTokens {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("token status=%d body=%s", rec.Code, rec.Body.String())
	}
	var tok oidcTokens
	if err := json.Unmarshal(rec.Body.Bytes(), &tok); err != nil {
		t.Fatalf("token decode: %v body=%s", err, rec.Body.String())
	}
	if tok.AccessToken == "" || tok.IDToken == "" {
		t.Fatalf("incomplete token response: %s", rec.Body.String())
	}
	return tok
}

func jwsSegments(t *testing.T, token string) (header, payload, sig string) {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWS: %q", token)
	}
	return parts[0], parts[1], parts[2]
}

func decodeSegment(t *testing.T, seg string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(seg)
	if err != nil {
		t.Fatalf("decode JWS segment: %v", err)
	}
	return raw
}

func idTokenSid(t *testing.T, token string) string {
	t.Helper()
	_, payload, _ := jwsSegments(t, token)
	var claims struct {
		Sid string `json:"sid"`
	}
	if err := json.Unmarshal(decodeSegment(t, payload), &claims); err != nil {
		t.Fatalf("id_token claims: %v", err)
	}
	return claims.Sid
}

// setClientURIs points a seeded client at a post-logout page and/or a
// back-channel logout endpoint. The seed cannot express these (023c §7.4).
func (e *oidcEnv) setClientURIs(t *testing.T, clientID string, postLogout []string, backchannel string) {
	t.Helper()
	var bc *string
	if backchannel != "" {
		bc = &backchannel
	}
	if _, err := e.sys.Exec(context.Background(),
		`UPDATE authn.clients SET post_logout_uris = $1, backchannel_logout_uri = $2
		  WHERE tenant_id = $3 AND client_id = $4`,
		postLogout, bc, e.tenantID, clientID); err != nil {
		t.Fatalf("set client URIs: %v", err)
	}
}

func (e *oidcEnv) sessionActive(t *testing.T, sessionID string) bool {
	t.Helper()
	var active bool
	if err := e.sys.QueryRow(context.Background(),
		`SELECT active FROM authn.sessions WHERE tenant_id = $1 AND id = $2`,
		e.tenantID, sessionID).Scan(&active); err != nil {
		t.Fatalf("read session %s: %v", sessionID, err)
	}
	return active
}

func (e *oidcEnv) countAuthn(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := e.sys.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

// countAudit reads audit.audit_log on the owner pool (the login-role pools have
// no grant on the audit schema).
func (e *oidcEnv) countAudit(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := e.owner.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("audit count: %v", err)
	}
	return n
}

// verifyLogoutToken checks the RP-side contract: the token is signed by the
// tenant's published JWKS key (EdDSA in the fixture) over header.payload.
func (e *oidcEnv) verifyLogoutToken(t *testing.T, disc discovery, token string) {
	t.Helper()
	header, payload, sig := jwsSegments(t, token)
	var h struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(decodeSegment(t, header), &h); err != nil {
		t.Fatalf("logout_token header: %v", err)
	}
	if h.Alg != "EdDSA" {
		t.Fatalf("logout_token alg = %q, want EdDSA", h.Alg)
	}
	rec := e.do(http.MethodGet, pathOf(t, disc.JWKSURI), nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("jwks status=%d body=%s", rec.Code, rec.Body.String())
	}
	var jwks struct {
		Keys []struct {
			Kty string `json:"kty"`
			Crv string `json:"crv"`
			X   string `json:"x"`
			Kid string `json:"kid"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &jwks); err != nil {
		t.Fatalf("jwks decode: %v body=%s", err, rec.Body.String())
	}
	var x string
	for _, k := range jwks.Keys {
		if k.Kid == h.Kid && k.Kty == "OKP" {
			x = k.X
		}
	}
	if x == "" {
		t.Fatalf("no JWKS Ed25519 key for kid %q (keys=%s)", h.Kid, rec.Body.String())
	}
	pubRaw, err := base64.RawURLEncoding.DecodeString(x)
	if err != nil || len(pubRaw) != ed25519.PublicKeySize {
		t.Fatalf("jwks key x is not an Ed25519 public key: %v (len=%d)", err, len(pubRaw))
	}
	sigRaw, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil {
		t.Fatalf("decode logout_token signature: %v", err)
	}
	if !ed25519.Verify(ed25519.PublicKey(pubRaw), []byte(header+"."+payload), sigRaw) {
		t.Fatal("logout_token signature does not verify against the published JWKS")
	}
}

// §8 #10: login → /end_session?id_token_hint=…&post_logout_redirect_uri=… → 302
// to the registered URI, session ended, tokens revoked, audited.
func TestEndSessionRPInitiated(t *testing.T) {
	e := newOIDCEnv(t)
	disc := e.discover(t)
	verifier := randomVerifier(t)
	code := e.authorize(t, disc, webClientID, verifier)
	tok := decodeTokens(t, e.exchangeCode(t, disc, webClientID, verifier, code))

	sid := idTokenSid(t, tok.IDToken)
	if sid == "" {
		t.Fatal("id_token carries no sid claim (023c §8 #1)")
	}
	after := "https://client.test/after-logout"
	e.setClientURIs(t, webClientID, []string{after}, "")

	rec := e.do(http.MethodGet, "/t/"+e.slug+"/end_session?"+url.Values{
		"id_token_hint":            {tok.IDToken},
		"post_logout_redirect_uri": {after},
	}.Encode(), nil, nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("end_session status=%d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != after {
		t.Errorf("post-logout redirect = %q, want %q", got, after)
	}
	if e.sessionActive(t, sid) {
		t.Error("session still active after /end_session")
	}
	if n := e.countAuthn(t,
		`SELECT count(*) FROM authn.refresh_tokens WHERE tenant_id=$1 AND session_id=$2 AND NOT revoked`,
		e.tenantID, sid); n != 0 {
		t.Errorf("%d live refresh tokens remain for the ended session", n)
	}
	if n := e.countAuthn(t,
		`SELECT count(*) FROM authn.access_tokens WHERE tenant_id=$1 AND session_id=$2 AND NOT revoked`,
		e.tenantID, sid); n != 0 {
		t.Errorf("%d live access tokens remain for the ended session", n)
	}
	if n := e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log WHERE tenant_id=$1 AND action='authn.session.logout'`,
		e.tenantID); n == 0 {
		t.Error("no authn.session.logout audit row")
	}
}

// §8 #11: an RP registered with backchannel_logout_uri receives a logout_token
// whose signature verifies against JWKS and whose sid matches the id_token's.
func TestBackChannelLogoutDelivered(t *testing.T) {
	tokens := make(chan string, 4)
	rp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("RP parse form: %v", err)
		}
		tokens <- r.Form.Get("logout_token")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer rp.Close()

	e := newOIDCEnv(t)
	disc := e.discover(t)
	verifier := randomVerifier(t)
	code := e.authorize(t, disc, webClientID, verifier)
	tok := decodeTokens(t, e.exchangeCode(t, disc, webClientID, verifier, code))
	sid := idTokenSid(t, tok.IDToken)
	if sid == "" {
		t.Fatal("id_token carries no sid claim")
	}
	e.setClientURIs(t, webClientID, []string{"https://client.test/after-logout"}, rp.URL)

	// 034a §3.6: delivery runs through the outbox relay, not an in-request
	// POST — pump this env's provider deliverer (pub=nil: facts wait here).
	relayCtx, relayCancel := context.WithCancel(context.Background())
	defer relayCancel()
	go authn.NewOutboxRelay(e.sys, nil, e.deliverer, 50*time.Millisecond, 100, testLog()).Run(relayCtx)

	rec := e.do(http.MethodGet, "/t/"+e.slug+"/end_session?"+url.Values{
		"id_token_hint": {tok.IDToken},
	}.Encode(), nil, nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("end_session status=%d body=%s", rec.Code, rec.Body.String())
	}

	select {
	case lt := <-tokens:
		if lt == "" {
			t.Fatal("RP received an empty logout_token")
		}
		e.verifyLogoutToken(t, disc, lt)
		_, payload, _ := jwsSegments(t, lt)
		var claims struct {
			Sid string `json:"sid"`
		}
		if err := json.Unmarshal(decodeSegment(t, payload), &claims); err != nil {
			t.Fatalf("logout_token claims: %v", err)
		}
		if claims.Sid != sid {
			t.Errorf("logout_token sid = %q, want %q (the id_token sid)", claims.Sid, sid)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no back-channel logout_token delivered to the RP")
	}

	// The delivery is audited after the POST returns; give the goroutine a beat.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if e.countAudit(t,
			`SELECT count(*) FROM audit.audit_log WHERE tenant_id=$1 AND action='authn.logout.delivered'`,
			e.tenantID) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no authn.logout.delivered audit row")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
