//go:build integration

package main

// 032ed §13 integration proofs for the B10 danger zone (I7–I9) and the A14
// sign-out escalation (I10–I11) — the account's destructive actions in one
// file. Everything runs the REAL composition (see account_sessions_integration_
// test.go's header for why the files are cmd/asmita's, §15 C28).

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authn"
	"github.com/VinodAtwal/Asmita/modules/directory"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// TestAccountDangerDeactivate covers I7–I9: one deactivate action and its
// consequences — the same-tx status/outbox/audit triple, the containment that
// follows it, and the deny-closed sign-in — plus the idempotency of a second
// attempt (032ed §13).
func TestAccountDangerDeactivate(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	ctx := context.Background()
	cookie := accountSession(t, e)
	subject := authn.SeedSubject

	// The zone renders the one shipped card (the deferred Delete flow is never
	// named — 032ed §8/C1).
	page := e.do(http.MethodGet, accountURL(e, "/account/danger"), cookie, nil)
	require.Equal(t, http.StatusOK, page.Code, "danger status=%d body=%s", page.Code, page.Body.String())
	require.Contains(t, page.Body.String(), "Danger zone")
	require.NotContains(t, page.Body.String(), "Delete", "the deferred Delete flow must not be named")

	// A fresh session deactivates directly — no step-up interposed (U10's live
	// counterpart; the gate itself is I17's proof).
	rec := e.do(http.MethodPost, accountURL(e, "/account/danger"), withOrigin(cookie),
		url.Values{"action": {"deactivate"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "deactivate status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "state=signed_out")

	// I7 — status flip + one outbox event + one audit row, all in one tx.
	var status string
	require.NoError(t, e.sys.QueryRow(ctx,
		`SELECT status FROM directory.users WHERE tenant_id=$1 AND id=$2::uuid`,
		e.tenantID, subject).Scan(&status), "read the user status")
	require.Equal(t, "disabled", status, "Deactivate must flip the status")
	require.Equal(t, 1, e.countAuthn(t, `
SELECT count(*) FROM directory.outbox WHERE tenant_id=$1 AND subject='iam.v1.user.status_changed'`,
		e.tenantID), "exactly one outbox event")
	require.Equal(t, 1, e.countAudit(t, `
SELECT count(*) FROM audit.audit_log
WHERE tenant_id=$1 AND action='user.status_changed' AND payload::text LIKE '%self_service%'`,
		e.tenantID), "exactly one metadata-only audit row")

	// I8 — containment: every session of the subject is gone (index O3) and
	// the cookie pair is swept by the redirect.
	require.Equal(t, 0, e.activeSessions(t, subject), "RevokeAllForSubject must have run")
	for _, name := range []string{"asmita_session", "__Host-asmita_session"} {
		c := cookieNamed(rec.Result().Cookies(), name)
		require.NotNil(t, c, "deactivate must sweep %s", name)
		require.Negative(t, c.MaxAge, "the swept %s cookie must be expired", name)
	}

	// A second attempt writes no second event: the dead session cannot even
	// reach the handler…
	rec2 := e.do(http.MethodPost, accountURL(e, "/account/danger"), withOrigin(cookie),
		url.Values{"action": {"deactivate"}})
	require.Equal(t, http.StatusFound, rec2.Code, "the ended session must hit the login gate, body=%s", rec2.Body.String())
	require.Contains(t, rec2.Header().Get("Location"), "error=login_required")

	// …and the service-level idempotency (contract.UserWriter.Deactivate's own
	// contract) is asserted directly: an already-disabled subject returns nil
	// and writes nothing.
	writer := directory.NewUserWriter(directory.UserDeps{
		TenantPool: e.tenantPool, SystemPool: e.sys,
		Audit: audit.NewStore(e.owner), Log: testLog(),
	})
	require.NoError(t, writer.Deactivate(ctx, e.tenantID, e.region, subject),
		"a repeat Deactivate is a no-op")
	require.Equal(t, 1, e.countAuthn(t, `
SELECT count(*) FROM directory.outbox WHERE tenant_id=$1 AND subject='iam.v1.user.status_changed'`,
		e.tenantID), "the repeat must add no outbox event")
	require.Equal(t, 1, e.countAudit(t, `
SELECT count(*) FROM audit.audit_log
WHERE tenant_id=$1 AND action='user.status_changed' AND payload::text LIKE '%self_service%'`,
		e.tenantID), "the repeat must add no audit row")

	// I9 — deny-closed sign-in: the identifier no longer resolves.
	_, err := directory.NewIdentifierResolver(e.tenantPool).
		ResolveSubject(ctx, e.tenantID, itLoginIdentifier)
	require.ErrorIs(t, err, directorycontract.ErrUserNotFound,
		"a disabled subject must not resolve for sign-in")
}

// I10 — A14's escalation: three distinct actions on one page. sign_out_others
// ends every OTHER session and leaves this one resolvable; sign_out_everywhere
// ends all of them and sweeps the cookie pair.
func TestLogoutConfirmEscalation(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	first := accountSession(t, e)
	second := accountSession(t, e)

	// The confirm renders the live device count and all three actions.
	page := e.do(http.MethodGet, accountURL(e, "/logout"), first, nil)
	require.Equal(t, http.StatusOK, page.Code, "logout status=%d body=%s", page.Code, page.Body.String())
	body := page.Body.String()
	require.Contains(t, body, "<h1>Sign out?</h1>")
	require.Contains(t, body, "You&#39;re signed in on 2 devices.")
	require.Contains(t, body, `name="action" value="sign_out"`)
	require.Contains(t, body, `name="action" value="sign_out_others"`)
	require.Contains(t, body, `name="action" value="sign_out_everywhere"`)
	require.Contains(t, body,
		"This signs you out on every device, including this one. This can take a moment.")

	// sign_out_others ⇒ PRG to the account home notice; the other dies, this
	// one stays resolvable.
	rec := e.do(http.MethodPost, accountURL(e, "/logout"), withOrigin(first),
		url.Values{"action": {"sign_out_others"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "others status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "/account?notice=others_signed_out")
	require.Equal(t, 1, e.activeSessions(t, authn.SeedSubject), "only the other session must be ended")
	alive := e.do(http.MethodGet, accountURL(e, "/account"), first, nil)
	require.Equal(t, http.StatusOK, alive.Code, "the current session must stay resolvable, body=%s", alive.Body.String())
	gone := e.do(http.MethodGet, accountURL(e, "/account"), second, nil)
	require.Equal(t, http.StatusFound, gone.Code, "the other session must be gone, status=%d", gone.Code)

	// sign_out_everywhere ⇒ every session ends and the cookie pair is swept.
	rec = e.do(http.MethodPost, accountURL(e, "/logout"), withOrigin(first),
		url.Values{"action": {"sign_out_everywhere"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "everywhere status=%d body=%s", rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "state=signed_out")
	require.Equal(t, 0, e.activeSessions(t, authn.SeedSubject), "no session may survive")
	swept := rec.Result().Cookies()
	for _, name := range []string{"asmita_session", "__Host-asmita_session"} {
		c := cookieNamed(swept, name)
		require.NotNil(t, c, "everywhere must sweep %s", name)
		require.Negative(t, c.MaxAge, "the swept %s cookie must be expired", name)
	}
}

// I11 — an injected store fault on resolve answers 500 with NO cookie sweep:
// a fault never looks like a successful sign-out (033 rule).
func TestLogoutResolveFaultNoSweep(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	cookie := accountSession(t, e)
	ctx := context.Background()

	// The request pool (tenant_login ∈ tenant_app) loses its read on sessions;
	// the table owner (asmita) takes it back in cleanup.
	_, err := e.owner.Exec(ctx, `REVOKE SELECT ON authn.sessions FROM tenant_app`)
	require.NoError(t, err, "revoke the read")
	t.Cleanup(func() {
		if _, gErr := e.owner.Exec(context.Background(), `GRANT SELECT ON authn.sessions TO tenant_app`); gErr != nil {
			t.Errorf("restore the read: %v", gErr)
		}
	})

	rec := e.do(http.MethodPost, accountURL(e, "/logout"), withOrigin(cookie),
		url.Values{"action": {"sign_out"}})
	require.Equal(t, http.StatusInternalServerError, rec.Code, "fault status=%d body=%s", rec.Code, rec.Body.String())
	require.Empty(t, rec.Header().Values("Set-Cookie"), "a fault must never sweep the cookie")
	require.Equal(t, 1, e.activeSessions(t, authn.SeedSubject),
		"a fault must never end the session")
}
