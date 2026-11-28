//go:build integration

// 033 §6.2 I7/I20b/I21d: the webauthn self-service surface behind the real
// cookie resolver, the deny-closed default, and the session cookie minted at
// loginFinish (D21 — the fourth completion site).
package webauthn

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/descope/virtualwebauthn"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	auditstore "github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// insertCookieSession writes a live session row for the env's tenant so the
// production resolver has something to resolve.
func insertCookieSession(t *testing.T, e *waEnv, subject string) string {
	t.Helper()
	id := "sess-" + uuid.NewString()
	now := time.Now().UTC()
	_, err := e.sysP.Exec(context.Background(), `
INSERT INTO authn.sessions
  (tenant_id, region, id, subject, client_id, active, authenticated_at, issued_at, last_active_at,
   idle_expires_at, expires_at, aal, acr, amr, auth_method, remember_me, version)
VALUES ($1,$2,$3,$4,'test-client',true,$5,$5,$5,$6,$7,1,'urn:asmita:acr:pwd','{pwd}','pwd',false,0)`,
		e.tenant.ID, e.tenant.Region, id, subject, now, now.Add(12*time.Hour), now.Add(30*24*time.Hour))
	require.NoError(t, err, "insert session")
	return id
}

// newCookieCeremonyEnv is newCeremonyEnvWithPolicy with an injected session
// resolver (I7) instead of the fixed one.
func newCookieCeremonyEnv(t *testing.T, sessions SessionResolver) *ceremonyEnv {
	t.Helper()
	base := newWAEnv(t)
	deriver, err := NewDeriver("path", testOrigin, testRPID, true)
	require.NoError(t, err, "NewDeriver")
	sc, err := deriver.Derive("acme")
	require.NoError(t, err, "Derive")
	policies := map[tenantconfig.Key]any{
		KeyResidentKey:      "required",
		KeyRecentAuthWindow: 10 * time.Minute,
		KeyAllowListLogin:   true,
	}
	h := NewHandler(Deps{
		Deriver:    deriver,
		Manager:    NewManager(),
		Store:      base.store,
		Authorizer: &recordingAuthorizer{},
		Sessions:   sessions,
		Requests:   &fixedRequests{always: true},
		Effective: func(context.Context) (tenantconfig.Effective, bool) {
			return tenantconfig.Effective{Policies: policies}, true
		},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return &ceremonyEnv{waEnv: base, handler: h, scope: sc}
}

// ceremonyDo is ceremonyEnv.do with an optional Cookie header.
func ceremonyDo(t *testing.T, e *ceremonyEnv, method, path, body, cookie string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	ctx := issuer.WithTenant(req.Context(), e.tenant, "acme")
	req = req.WithContext(ctx)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

// I7 (033 §6.2): the production cookie resolver unblocks the self-service
// enrolment surface that DenyAllSessions refused; without a cookie it stays 401.
func TestCeremonyCookieResolverUnblocksSelfService(t *testing.T) {
	e := newCookieCeremonyEnv(t, nil) // sessions wired below, over this env's pools
	store := session.New(e.tenantP, auditstore.NewStore(e.tenantP), nil, nil, nil)
	res := session.NewResolver(store, slog.New(slog.NewTextHandler(io.Discard, nil)), true)
	e.handler = NewHandler(Deps{
		Deriver:    e.handler.deps.Deriver,
		Manager:    e.handler.deps.Manager,
		Store:      e.handler.deps.Store,
		Authorizer: e.handler.deps.Authorizer,
		Sessions:   SessionsFrom(res),
		Requests:   e.handler.deps.Requests,
		Effective:  e.handler.deps.Effective,
		Log:        e.handler.deps.Log,
	})

	// No cookie ⇒ unchanged 401 reauth_required.
	rec := ceremonyDo(t, e, http.MethodPost, "/webauthn/registration/begin", "", "")
	require.Equal(t, http.StatusUnauthorized, rec.Code, "no cookie body=%s", rec.Body.String())

	// A live session cookie ⇒ the ceremony begins.
	id := insertCookieSession(t, e.waEnv, "alice")
	rec = ceremonyDo(t, e, http.MethodPost, "/webauthn/registration/begin", "",
		"__Host-asmita_session="+id)
	require.Equal(t, http.StatusOK, rec.Code, "with cookie body=%s", rec.Body.String())
	require.Contains(t, rec.Body.String(), "publicKey")
}

// I20b (033 §6.2/D32): the constructor default is deny-closed — no resolver
// wired ⇒ 401, never a rendered ceremony.
func TestCeremonyDenyAllSessionsDefault(t *testing.T) {
	e := newCookieCeremonyEnv(t, nil) // nil ⇒ NewHandler installs DenyAllSessions
	insertCookieSession(t, e.waEnv, "alice")
	rec := ceremonyDo(t, e, http.MethodPost, "/webauthn/registration/begin", "",
		"__Host-asmita_session=anything")
	require.Equal(t, http.StatusUnauthorized, rec.Code, "deny-all body=%s", rec.Body.String())
	require.Contains(t, rec.Body.String(), "reauth_required")

	rec = ceremonyDo(t, e, http.MethodGet, "/webauthn/credentials", "", "")
	require.Equal(t, http.StatusUnauthorized, rec.Code, "credentials body=%s", rec.Body.String())
}

// I21d (033 §6.2): loginFinish — the fourth completion site — carries a
// browser-session session cookie (no Max-Age; remember exists only on A2).
func TestCeremonyLoginFinishSetsSessionCookie(t *testing.T) {
	e := newCeremonyEnv(t)
	auth := newPlatformAuthenticator()
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	e.register(t, auth, cred)

	rec := e.login(t, auth, cred, `{"auth_request_id":"req-1"}`, "?auth_request_id=req-1")
	require.Equal(t, http.StatusOK, rec.Code, "login/finish body=%s", rec.Body.String())

	raw := strings.Join(rec.Header().Values("Set-Cookie"), "\n")
	require.NotContains(t, raw, "Max-Age", "the completion cookie is a browser-session cookie: %s", raw)
	c := cookieNamed(rec.Result().Cookies(), "__Host-asmita_session")
	require.NotNil(t, c, "no __Host-asmita_session in %q", raw)
	require.NotEmpty(t, c.Value)
	require.True(t, c.Secure, "https deployment ⇒ Secure")
	require.True(t, c.HttpOnly)
	require.Equal(t, http.SameSiteLaxMode, c.SameSite)
	require.Equal(t, "/", c.Path)
	require.Zero(t, c.MaxAge)
}

// cookieNamed is the local Set-Cookie lookup (cmd-side helpers are a different
// package).
func cookieNamed(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}
