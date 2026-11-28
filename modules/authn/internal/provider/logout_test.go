package provider

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
)

// fanoutCtx is the request context the fan-out expects: a resolved tenant and
// its slug (issuer + RLS).
func fanoutCtx() context.Context {
	return issuer.WithTenant(context.Background(), tenancy.Tenant{ID: "t", Region: "local"}, "t")
}

// deliverEvent builds the work-row event appendLogoutDeliveries writes
// (034a §3.6 E10): one member, one session, the tenant slug for the issuer
// rebuild DeliverLogout performs.
func deliverEvent(clientID string) evbus.Event {
	payload, err := json.Marshal(opstorage.LogoutDelivery{
		SessionID: "sess-1", ClientID: clientID, Subject: "user-1", TenantSlug: "t",
	})
	if err != nil {
		panic(err)
	}
	return evbus.Event{ID: "e1", TenantID: "t", Region: "local", Payload: payload}
}

// testSigningKey is a tenant signing key over an in-memory ed25519 pair.
type testSigningKey struct {
	priv ed25519.PrivateKey
	kid  string
}

func (k testSigningKey) SignatureAlgorithm() jose.SignatureAlgorithm { return jose.EdDSA }
func (k testSigningKey) Key() any                                    { return k.priv }
func (k testSigningKey) ID() string                                  { return k.kid }

type recordedAudit struct {
	action  string
	actor   string
	entity  string
	payload map[string]any
}

// fakeLogoutStore stands in for *opstorage.Storage in unit tests.
type fakeLogoutStore struct {
	mu      sync.Mutex
	targets []opstorage.LogoutTarget
	key     testSigningKey
	audits  []recordedAudit
}

func (f *fakeLogoutStore) LogoutTargets(context.Context, string) ([]opstorage.LogoutTarget, error) {
	return f.targets, nil
}

func (f *fakeLogoutStore) SigningKey(context.Context) (op.SigningKey, error) { return f.key, nil }

func (f *fakeLogoutStore) RecordAuthnAudit(_ context.Context, action, actor, entity string, payload []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	var body map[string]any
	_ = json.Unmarshal(payload, &body)
	f.audits = append(f.audits, recordedAudit{action: action, actor: actor, entity: entity, payload: body})
	return nil
}

func (f *fakeLogoutStore) auditActions() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.audits))
	for _, a := range f.audits {
		out = append(out, a.action)
	}
	return out
}

func newTestFanout(t *testing.T, store *fakeLogoutStore, insecure bool) *logoutFanout {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	store.key = testSigningKey{priv: priv, kid: "kid-1"}
	resolver, err := issuer.New("https://op.test", "path", true)
	if err != nil {
		t.Fatalf("resolver: %v", err)
	}
	return newLogoutFanout(store, resolver, slog.New(slog.NewTextHandler(io.Discard, nil)),
		insecure, []time.Duration{time.Millisecond})
}

// 023c §8 #2: the logout_token carries aud=[client_id], sub AND sid, the events
// member, no nonce, exp-iat ≤ 5m, a unique jti, signed by the tenant key.
func TestLogoutTokenClaims(t *testing.T) {
	store := &fakeLogoutStore{}
	f := newTestFanout(t, store, false)

	tok, err := f.mint(context.Background(), "https://op.test/t/acme", "user-1", "client-1", "sess-1")
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	parsed, err := jose.ParseSigned(tok, []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil {
		t.Fatalf("parse signed: %v", err)
	}
	// Back-Channel Logout 1.0 §2.1 RECOMMENDS typ=logout+jwt, not the generic
	// JWT an id_token carries (RFC 8725 §3.11) — 034a §8 Q-A11.
	if got := parsed.Signatures[0].Protected.ExtraHeaders[jose.HeaderType]; got != "logout+jwt" {
		t.Errorf("typ = %v, want logout+jwt", got)
	}
	payload, err := parsed.Verify(store.key.priv.Public())
	if err != nil {
		t.Fatalf("signature does not verify against the tenant key: %v", err)
	}
	var claims oidc.LogoutTokenClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatalf("unmarshal claims: %v", err)
	}
	if claims.Issuer != "https://op.test/t/acme" {
		t.Errorf("iss = %q", claims.Issuer)
	}
	if claims.Subject != "user-1" {
		t.Errorf("sub = %q", claims.Subject)
	}
	if claims.SessionID != "sess-1" {
		t.Errorf("sid = %q", claims.SessionID)
	}
	if len(claims.Audience) != 1 || claims.Audience[0] != "client-1" {
		t.Errorf("aud = %v, want [client-1]", claims.Audience)
	}
	if _, ok := claims.Events["http://schemas.openid.net/event/backchannel-logout"]; !ok {
		t.Errorf("events = %v, want the backchannel-logout member", claims.Events)
	}
	if claims.JWTID == "" {
		t.Error("jti is empty")
	}
	if d := claims.Expiration.AsTime().Sub(claims.IssuedAt.AsTime()); d <= 0 || d > 5*time.Minute {
		t.Errorf("exp-iat = %v, want (0, 5m]", d)
	}
	var raw map[string]any
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatalf("unmarshal raw: %v", err)
	}
	if _, ok := raw["nonce"]; ok {
		t.Error("logout_token must not carry a nonce")
	}
	if _, ok := raw["sid"]; !ok {
		t.Error("logout_token must carry sid")
	}

	// Unique jti per token.
	second, err := f.mint(context.Background(), "https://op.test/t/acme", "user-1", "client-1", "sess-1")
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	p2, _ := jose.ParseSigned(second, []jose.SignatureAlgorithm{jose.EdDSA})
	body2 := p2.UnsafePayloadWithoutVerification()
	var claims2 oidc.LogoutTokenClaims
	_ = json.Unmarshal(body2, &claims2)
	if claims2.JWTID == claims.JWTID {
		t.Error("two logout tokens share a jti")
	}
}

// 023c §8 #8: URIs are https-only unless the env flag permits loopback/private.
func TestLogoutAllowedURI(t *testing.T) {
	secure := newTestFanout(t, &fakeLogoutStore{}, false)
	dev := newTestFanout(t, &fakeLogoutStore{}, true)
	cases := []struct {
		name string
		f    *logoutFanout
		uri  string
		want bool
	}{
		{"https ok", secure, "https://rp.test/logout", true},
		{"http rejected when secure", secure, "http://rp.test/logout", false},
		{"http loopback allowed in dev", dev, "http://127.0.0.1:8080/logout", true},
		{"http localhost allowed in dev", dev, "http://localhost:8080/logout", true},
		{"http private allowed in dev", dev, "http://192.168.1.10/logout", true},
		{"http public rejected even in dev", dev, "http://rp.test/logout", false},
		{"garbage rejected", secure, "://nope", false},
		{"relative rejected", secure, "/logout", false},
		{"empty rejected", secure, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.f.allowedURI(tc.uri); got != tc.want {
				t.Errorf("allowedURI(%q) = %v, want %v", tc.uri, got, tc.want)
			}
		})
	}
}

// 023c §8: delivery succeeds on 204, is not chased on 302, retries on 500.
func TestLogoutDeliverOutcomes(t *testing.T) {
	t.Run("204 delivered", func(t *testing.T) {
		var hits atomic.Int32
		rp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse form: %v", err)
			}
			if r.Form.Get("logout_token") == "" {
				t.Error("logout_token missing")
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		defer rp.Close()

		store := &fakeLogoutStore{targets: []opstorage.LogoutTarget{{ClientID: "client-1", URI: rp.URL}}}
		f := newTestFanout(t, store, true)
		if err := f.DeliverLogout(fanoutCtx(), deliverEvent("client-1")); err != nil {
			t.Fatalf("DeliverLogout: %v", err)
		}
		if got := hits.Load(); got != 1 {
			t.Errorf("hits = %d, want 1", got)
		}
		if got := store.auditActions(); len(got) != 1 || got[0] != "authn.logout.delivered" {
			t.Errorf("audits = %v, want [authn.logout.delivered]", got)
		}
	})

	t.Run("302 is a failure, not chased", func(t *testing.T) {
		var hits atomic.Int32
		rp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			http.Redirect(w, r, "http://elsewhere.test/", http.StatusFound)
		}))
		defer rp.Close()

		store := &fakeLogoutStore{targets: []opstorage.LogoutTarget{{ClientID: "client-1", URI: rp.URL}}}
		f := newTestFanout(t, store, true)
		if err := f.DeliverLogout(fanoutCtx(), deliverEvent("client-1")); err == nil {
			t.Fatal("DeliverLogout succeeded on 302, want error for the relay reschedule")
		}
		// attempts = retries + 1 = 4; a chased redirect would add more.
		if got := hits.Load(); got != int32(logoutRetries+1) {
			t.Errorf("hits = %d, want %d", got, logoutRetries+1)
		}
		got := store.auditActions()
		if len(got) != 1 || got[0] != "authn.logout.delivery_failed" {
			t.Errorf("audits = %v, want [authn.logout.delivery_failed]", got)
		}
	})

	t.Run("500 retried then audited", func(t *testing.T) {
		var hits atomic.Int32
		rp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer rp.Close()

		store := &fakeLogoutStore{targets: []opstorage.LogoutTarget{{ClientID: "client-1", URI: rp.URL}}}
		f := newTestFanout(t, store, true)
		if err := f.DeliverLogout(fanoutCtx(), deliverEvent("client-1")); err == nil {
			t.Fatal("DeliverLogout succeeded on 500, want error for the relay reschedule")
		}
		if got := hits.Load(); got != int32(logoutRetries+1) {
			t.Errorf("hits = %d, want %d", got, logoutRetries+1)
		}
		got := store.auditActions()
		if len(got) != 1 || got[0] != "authn.logout.delivery_failed" {
			t.Errorf("audits = %v, want [authn.logout.delivery_failed]", got)
		}
	})
}

// 023c §8 #8: a client with no endpoint and an insecure URI are both audited as
// skipped, and no request leaves the process.
func TestLogoutSkipReasons(t *testing.T) {
	t.Run("no endpoint", func(t *testing.T) {
		store := &fakeLogoutStore{targets: []opstorage.LogoutTarget{{ClientID: "c-nourl"}}}
		f := newTestFanout(t, store, false)
		if err := f.DeliverLogout(fanoutCtx(), deliverEvent("c-nourl")); err != nil {
			t.Fatalf("DeliverLogout: %v", err)
		}
		audits := store.audits
		if len(audits) != 1 || audits[0].action != "authn.logout.skipped" {
			t.Fatalf("audits = %v, want one skipped", store.auditActions())
		}
		if audits[0].payload["reason"] != "no_endpoint" {
			t.Errorf("reason = %v, want no_endpoint", audits[0].payload["reason"])
		}
	})

	t.Run("insecure uri", func(t *testing.T) {
		store := &fakeLogoutStore{targets: []opstorage.LogoutTarget{{ClientID: "c-http", URI: "http://rp.test/logout"}}}
		f := newTestFanout(t, store, false)
		if err := f.DeliverLogout(fanoutCtx(), deliverEvent("c-http")); err != nil {
			t.Fatalf("DeliverLogout: %v", err)
		}
		audits := store.audits
		if len(audits) != 1 || audits[0].action != "authn.logout.skipped" {
			t.Fatalf("audits = %v, want one skipped", store.auditActions())
		}
		if audits[0].payload["reason"] != "insecure_uri" {
			t.Errorf("reason = %v, want insecure_uri", audits[0].payload["reason"])
		}
	})
}

// TestLogoutDialGuard: the dial guard rejects non-public addresses even when a
// URI passed the scheme check (023c §6 threat vector 1, DNS-rebind defence).
func TestLogoutDialGuard(t *testing.T) {
	f := newTestFanout(t, &fakeLogoutStore{}, false)
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.1", "169.254.169.254", "::1", "fd00::1"} {
		parsed := net.ParseIP(ip)
		if parsed == nil {
			t.Fatalf("bad test ip %q", ip)
		}
		if f.allowedIP(parsed) {
			t.Errorf("allowedIP(%s) = true, want false", ip)
		}
	}
	if !f.allowedIP(net.ParseIP("93.184.216.34")) {
		t.Error("public address rejected")
	}
}

// U5 (034a §4): every DeliverLogout invocation mints a FRESH logout_token —
// two invocations of the same work row POST two distinct, validly signed
// tokens (research F4: no cached/replayed token).
func TestU5FreshTokenPerInvocation(t *testing.T) {
	var mu sync.Mutex
	var tokens []string
	rp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		tokens = append(tokens, r.Form.Get("logout_token"))
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer rp.Close()

	store := &fakeLogoutStore{targets: []opstorage.LogoutTarget{{ClientID: "client-1", URI: rp.URL}}}
	f := newTestFanout(t, store, true)
	ev := deliverEvent("client-1")

	for i := 0; i < 2; i++ {
		if err := f.DeliverLogout(fanoutCtx(), ev); err != nil {
			t.Fatalf("DeliverLogout #%d: %v", i+1, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(tokens) != 2 {
		t.Fatalf("POSTs = %d, want 2", len(tokens))
	}
	if tokens[0] == tokens[1] {
		t.Fatal("two invocations delivered the same logout_token (cached/replayed)")
	}
	jtis := make([]string, 2)
	for i, tok := range tokens {
		parsed, err := jose.ParseSigned(tok, []jose.SignatureAlgorithm{jose.EdDSA})
		if err != nil {
			t.Fatalf("parse token %d: %v", i, err)
		}
		payload, err := parsed.Verify(store.key.priv.Public())
		if err != nil {
			t.Fatalf("token %d does not verify against the tenant key: %v", i, err)
		}
		var claims oidc.LogoutTokenClaims
		if err := json.Unmarshal(payload, &claims); err != nil {
			t.Fatalf("claims %d: %v", i, err)
		}
		jtis[i] = claims.JWTID
	}
	if jtis[0] == "" || jtis[0] == jtis[1] {
		t.Errorf("jtis = %q/%q, want two distinct non-empty values", jtis[0], jtis[1])
	}
}

// U6's deliver-side half (034a §4): a member whose membership went since the
// work row was written (grant revoked ⇒ target gone) is self-healing — a
// skipped{client_gone} audit, a nil error (the row publishes), no POST.
func TestU6ClientGoneSkipped(t *testing.T) {
	var hits atomic.Int32
	rp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer rp.Close()

	// The row names client-1; the live membership only has other-client.
	store := &fakeLogoutStore{targets: []opstorage.LogoutTarget{{ClientID: "other-client", URI: rp.URL}}}
	f := newTestFanout(t, store, true)
	if err := f.DeliverLogout(fanoutCtx(), deliverEvent("client-1")); err != nil {
		t.Fatalf("DeliverLogout: %v", err)
	}
	if got := hits.Load(); got != 0 {
		t.Errorf("POSTs = %d, want 0 (member gone)", got)
	}
	audits := store.audits
	if len(audits) != 1 || audits[0].action != "authn.logout.skipped" {
		t.Fatalf("audits = %v, want one skipped", store.auditActions())
	}
	if audits[0].payload["reason"] != "client_gone" {
		t.Errorf("reason = %v, want client_gone", audits[0].payload["reason"])
	}
}
