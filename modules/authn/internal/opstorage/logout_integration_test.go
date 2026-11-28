//go:build integration

package opstorage

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	auditstore "github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// 023c §8 #3: TerminateSessionFromRequest with a sid ends exactly that session
// (and contains its tokens); with no id_token_hint it ends every session of the
// user.
func TestTerminateSessionFromRequestSid(t *testing.T) {
	e := newRotateEnv(t, "logout-user", "logout-client")
	req1, sess1 := e.login(t, "logout-client")
	req2, sess2 := e.login(t, "logout-client")
	access1, refresh1 := e.exchange(t, req1, "logout-client")
	access2, refresh2 := e.exchange(t, req2, "logout-client")

	redirect, err := e.st.TerminateSessionFromRequest(e.ctx, &op.EndSessionRequest{
		UserID:            e.subject,
		ClientID:          "logout-client",
		IDTokenHintClaims: &oidc.IDTokenClaims{SessionID: sess1},
		RedirectURI:       "https://client.test/post-logout",
	})
	if err != nil {
		t.Fatalf("TerminateSessionFromRequest: %v", err)
	}
	if redirect != "https://client.test/post-logout" {
		t.Errorf("redirect = %q", redirect)
	}

	// The hinted session is gone; its tokens are revoked.
	if e.sessionActive(t, sess1) {
		t.Error("hinted session still active")
	}
	if !e.refreshState(t, hashRefreshToken(refresh1)).revoked {
		t.Error("hinted session's refresh token not revoked")
	}
	if !e.accessRevoked(t, access1) {
		t.Error("hinted session's access token not revoked")
	}
	// The other session survives with everything live.
	if !e.sessionActive(t, sess2) {
		t.Error("a session without the hint was ended")
	}
	if e.refreshState(t, hashRefreshToken(refresh2)).revoked {
		t.Error("an unrelated session's refresh token was revoked")
	}
	if e.accessRevoked(t, access2) {
		t.Error("an unrelated session's access token was revoked")
	}
	if n := e.auditCount(t, "authn.session.ended"); n == 0 {
		t.Error("no authn.session.ended audit row")
	}
}

func TestTerminateSessionFromRequestNoHint(t *testing.T) {
	e := newRotateEnv(t, "logout-user2", "logout-client")
	req1, sess1 := e.login(t, "logout-client")
	req2, sess2 := e.login(t, "logout-client")
	_, refresh1 := e.exchange(t, req1, "logout-client")
	_, refresh2 := e.exchange(t, req2, "logout-client")

	// No id_token_hint ⇒ nil claims; must not panic, must end all sessions.
	if _, err := e.st.TerminateSessionFromRequest(e.ctx, &op.EndSessionRequest{
		UserID:   e.subject,
		ClientID: "logout-client",
	}); err != nil {
		t.Fatalf("TerminateSessionFromRequest: %v", err)
	}
	for _, sid := range []string{sess1, sess2} {
		if e.sessionActive(t, sid) {
			t.Errorf("session %s still active after hint-less logout", sid)
		}
	}
	for _, r := range []string{refresh1, refresh2} {
		if !e.refreshState(t, hashRefreshToken(r)).revoked {
			t.Error("refresh token not revoked by hint-less logout")
		}
	}
}

// 023c §8 #4/#12: /revoke resolves a refresh value by hash and cascades to the
// grant's access tokens in the same tx; an unknown token is a 200 no-op.
func TestRevokeCascadeAndDenylist(t *testing.T) {
	e := newRotateEnv(t, "revoke-user", "revoke-client")
	req, _ := e.login(t, "revoke-client")
	access, refresh := e.exchange(t, req, "revoke-client")

	// The engine calls GetRefreshTokenInfo with the raw value and forwards its
	// second return value into RevokeToken (023c §7.5).
	subject, tid, err := e.st.GetRefreshTokenInfo(e.ctx, "revoke-client", refresh)
	if err != nil {
		t.Fatalf("GetRefreshTokenInfo: %v", err)
	}
	if tid == refresh {
		t.Error("GetRefreshTokenInfo returned the raw value, not the stored hash")
	}
	if tid != hashRefreshToken(refresh) {
		t.Errorf("GetRefreshTokenInfo second value = %q, want sha256(value)", tid)
	}
	before := e.auditCount(t, "authn.token.revoked")
	if oerr := e.st.RevokeToken(e.ctx, tid, subject, "revoke-client"); oerr != nil {
		t.Fatalf("RevokeToken: %v", oerr)
	}
	if !e.refreshState(t, hashRefreshToken(refresh)).revoked {
		t.Error("refresh token not revoked")
	}
	if !e.accessRevoked(t, access) {
		t.Error("cascade did not revoke the grant's access token")
	}
	if after := e.auditCount(t, "authn.token.revoked"); after != before+1 {
		t.Errorf("audit rows = %d, want %d", after, before+1)
	}

	// The revoked value can no longer rotate (023c §8 #4, BL-1): the hashed
	// lookup in TokenRequestByRefreshToken finds a revoked row and fails.
	if _, err := e.st.TokenRequestByRefreshToken(e.ctx, refresh); !errors.Is(err, op.ErrInvalidRefreshToken) {
		t.Fatalf("revoked refresh value re-used: err = %v, want ErrInvalidRefreshToken", err)
	}

	// Unknown token: no error, no new audit row.
	before = e.auditCount(t, "authn.token.revoked")
	if oerr := e.st.RevokeToken(e.ctx, "not-a-token", e.subject, "revoke-client"); oerr != nil {
		t.Fatalf("unknown token returned an error: %v", oerr)
	}
	if after := e.auditCount(t, "authn.token.revoked"); after != before {
		t.Errorf("unknown token wrote an audit row (%d → %d)", before, after)
	}
}

// A JWT access token gets a jwt_denylist row when revoked (023d seam).
func TestRevokeJWTAccessTouchesDenylist(t *testing.T) {
	e := newRotateEnv(t, "deny-user", "deny-client")
	req, _ := e.login(t, "deny-client")
	access, _ := e.exchange(t, req, "deny-client")

	// 023d mints JWT access tokens; until then the flag is set directly.
	if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
		_, err := tx.Exec(e.ctx,
			`UPDATE authn.access_tokens SET token_type='jwt' WHERE tenant_id=$1 AND id=$2`,
			e.tenant.ID, access)
		return err
	}); err != nil {
		t.Fatalf("mark jwt: %v", err)
	}
	if oerr := e.st.RevokeToken(e.ctx, access, e.subject, "deny-client"); oerr != nil {
		t.Fatalf("RevokeToken: %v", oerr)
	}
	if n := e.count(t, `SELECT count(*) FROM authn.jwt_denylist WHERE jti=$1`, access); n != 1 {
		t.Errorf("denylist rows = %d, want 1", n)
	}
}

// 023c §8 #5: RevokeAllOthers keeps the current session and ends the rest.
func TestSessionWriterRevokeAllOthers(t *testing.T) {
	e := newRotateEnv(t, "others-user", "others-client")
	req1, sess1 := e.login(t, "others-client")
	req2, sess2 := e.login(t, "others-client")
	req3, sess3 := e.login(t, "others-client")
	_, refresh2 := e.exchange(t, req2, "others-client")
	_, refresh3 := e.exchange(t, req3, "others-client")
	_ = req1

	if err := e.st.SessionWriter().RevokeAllOthers(e.ctx, e.subject, sess1); err != nil {
		t.Fatalf("RevokeAllOthers: %v", err)
	}
	if !e.sessionActive(t, sess1) {
		t.Error("current session was ended")
	}
	for _, sid := range []string{sess2, sess3} {
		if e.sessionActive(t, sid) {
			t.Errorf("other session %s still active", sid)
		}
	}
	for _, r := range []string{refresh2, refresh3} {
		if !e.refreshState(t, hashRefreshToken(r)).revoked {
			t.Error("other session's refresh token not revoked")
		}
	}
}

// 023c §8 #6: RevokeGrant flips the grant, revokes only that client's tokens,
// and drops the client from every session membership.
func TestSessionWriterRevokeGrant(t *testing.T) {
	e := newRotateEnv(t, "grant-user", "client-a", "client-b")
	reqA, sessA := e.login(t, "client-a")
	reqB, _ := e.login(t, "client-b")
	accessA, refreshA := e.exchange(t, reqA, "client-a")
	accessB, refreshB := e.exchange(t, reqB, "client-b")

	if err := e.st.SessionWriter().RevokeGrant(e.ctx, e.subject, "client-a"); err != nil {
		t.Fatalf("RevokeGrant: %v", err)
	}
	if n := e.count(t, `SELECT count(*) FROM authn.grants WHERE subject=$1 AND client_id='client-a' AND revoked`, e.subject); n != 1 {
		t.Errorf("grant not revoked (rows=%d)", n)
	}
	if !e.refreshState(t, hashRefreshToken(refreshA)).revoked {
		t.Error("client-a refresh token not revoked")
	}
	if !e.accessRevoked(t, accessA) {
		t.Error("client-a access token not revoked")
	}
	if e.refreshState(t, hashRefreshToken(refreshB)).revoked {
		t.Error("client-b refresh token was revoked")
	}
	if e.accessRevoked(t, accessB) {
		t.Error("client-b access token was revoked")
	}
	if n := e.count(t,
		`SELECT count(*) FROM authn.session_clients WHERE session_id=$1 AND client_id='client-a'`, sessA); n != 0 {
		t.Errorf("client-a still a member of session %s", sessA)
	}
}

// 023c §8 #7: a session id owned by another subject is a no-op plus an audit row.
func TestSessionWriterRevokeOwnerScoping(t *testing.T) {
	e := newRotateEnv(t, "owner-user", "owner-client")
	_, sess := e.login(t, "owner-client")

	if err := e.st.SessionWriter().Revoke(e.ctx, "somebody-else", sess); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if !e.sessionActive(t, sess) {
		t.Error("a session was ended by a non-owner")
	}
	if n := e.auditCount(t, "authn.session.revoke_denied"); n != 1 {
		t.Errorf("denied-revoke audit rows = %d, want 1", n)
	}

	// The owner can end their own session.
	if err := e.st.SessionWriter().Revoke(e.ctx, e.subject, sess); err != nil {
		t.Fatalf("Revoke (owner): %v", err)
	}
	if e.sessionActive(t, sess) {
		t.Error("owner's session still active")
	}
}

// 023c §8 #13: the GlobalRevoker default ends every session and revokes every
// token for the subject.
func TestAdminRevokeAllForUser(t *testing.T) {
	e := newRotateEnv(t, "admin-user", "admin-client")
	req1, sess1 := e.login(t, "admin-client")
	req2, sess2 := e.login(t, "admin-client")
	access1, refresh1 := e.exchange(t, req1, "admin-client")
	access2, refresh2 := e.exchange(t, req2, "admin-client")

	if err := e.st.GlobalRevoker().RevokeAllForSubject(e.ctx, e.subject); err != nil {
		t.Fatalf("RevokeAllForSubject: %v", err)
	}
	for _, sid := range []string{sess1, sess2} {
		if e.sessionActive(t, sid) {
			t.Errorf("session %s still active", sid)
		}
	}
	for _, r := range []string{refresh1, refresh2} {
		if !e.refreshState(t, hashRefreshToken(r)).revoked {
			t.Error("refresh token not revoked")
		}
	}
	for _, a := range []string{access1, access2} {
		if !e.accessRevoked(t, a) {
			t.Error("access token not revoked")
		}
	}
	if n := e.auditCount(t, "authn.session.revoked"); n == 0 {
		t.Error("subject-wide revocation was not audited")
	}
}

// helpers on rotateEnv for 023c assertions.

func (e *rotateEnv) sessionActive(t *testing.T, sessionID string) bool {
	t.Helper()
	var active bool
	if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx, `SELECT active FROM authn.sessions WHERE id=$1`, sessionID).Scan(&active)
	}); err != nil {
		t.Fatalf("read session %s: %v", sessionID, err)
	}
	return active
}

func (e *rotateEnv) accessRevoked(t *testing.T, accessID string) bool {
	t.Helper()
	var revoked bool
	if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx, `SELECT revoked FROM authn.access_tokens WHERE id=$1`, accessID).Scan(&revoked)
	}); err != nil {
		t.Fatalf("read access token %s: %v", accessID, err)
	}
	return revoked
}

// I6 (034a §4): appendLogoutDeliveries runs inside the session-end tx. One
// session with two members — one with a back_channel_logout_uri, one without —
// yields exactly one authn.v1.logout.deliver work row, one
// authn.logout.skipped{reason:"no_endpoint"} audit and the session.ended audit
// in ONE tx (a rollback drops all three); a ctx without an issuer slug writes
// nothing at all. The seven-site conversion itself is proven by deletion:
// notifySessionEnded/SetNotifier are gone, so a missed caller fails go build.
func TestAppendLogoutDeliveriesInTx(t *testing.T) {
	t.Run("committed writes all three kinds", func(t *testing.T) {
		e := newDeliverEnv(t)
		req, sess := e.login(t, "dlv-uri")
		e.exchange(t, req, "dlv-uri") // binds the session_clients membership (token.go)
		e.addMember(t, sess, "dlv-nourl")

		if err := e.st.TerminateSession(e.ctx, e.subject, "dlv-uri"); err != nil {
			t.Fatalf("TerminateSession: %v", err)
		}

		// Exactly one deliver row, for the member that HAS an endpoint.
		deliveries := e.deliverPayloads(t)
		if len(deliveries) != 1 {
			t.Fatalf("deliver rows = %d, want 1", len(deliveries))
		}
		d := deliveries[0]
		if d.SessionID != sess || d.ClientID != "dlv-uri" || d.Subject != e.subject || d.TenantSlug != "t" {
			t.Errorf("delivery = %+v, want {session:%s client:dlv-uri subject:%s slug:t}",
				d, sess, e.subject)
		}
		// The empty-endpoint member is audited skipped, not delivered.
		if n := e.auditCount(t, "authn.logout.skipped"); n != 1 {
			t.Errorf("authn.logout.skipped rows = %d, want 1", n)
		}
		if reason := e.latestAuditPayloadField(t, "authn.logout.skipped", "reason"); reason != "no_endpoint" {
			t.Errorf("skipped reason = %q, want no_endpoint", reason)
		}
		// The session-end audit committed alongside them (same tx).
		if n := e.auditCount(t, "authn.session.ended"); n != 1 {
			t.Errorf("authn.session.ended rows = %d, want 1", n)
		}
		if e.sessionActive(t, sess) {
			t.Error("session still active after TerminateSession")
		}
	})

	t.Run("rollback drops all three", func(t *testing.T) {
		e := newDeliverEnv(t)
		req, sess := e.login(t, "dlv-uri")
		e.exchange(t, req, "dlv-uri") // binds the session_clients membership (token.go)
		e.addMember(t, sess, "dlv-nourl")

		// Replay TerminateSession's body on a tx we never commit: the four
		// calls that must be atomic together.
		tx, tenant, err := e.st.begin(e.ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = tx.Rollback(e.ctx) }()

		sids, err := e.st.clientSessionIDs(e.ctx, tx, tenant.ID, e.subject, "dlv-uri")
		if err != nil {
			t.Fatalf("clientSessionIDs: %v", err)
		}
		if len(sids) != 1 {
			t.Fatalf("sids = %v, want the one session", sids)
		}
		for _, sid := range sids {
			if err := e.st.endSessionTx(e.ctx, tx, tenant, sid, e.subject, "logout"); err != nil {
				t.Fatalf("endSessionTx: %v", err)
			}
		}
		payload, err := json.Marshal(map[string]any{"reason": "logout", "client_id": "dlv-uri"})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if err := e.st.recordAudit(e.ctx, tx, tenant, "authn.session.logout", "dlv-uri", e.subject, payload); err != nil {
			t.Fatalf("recordAudit: %v", err)
		}
		if err := e.st.appendLogoutDeliveries(e.ctx, tx, tenant, sids, e.subject); err != nil {
			t.Fatalf("appendLogoutDeliveries: %v", err)
		}
		// Inside the tx the end is visible (tenant_app can read sessions) —
		// proof the writes above executed before we throw them away.
		var active bool
		if err := tx.QueryRow(e.ctx, `SELECT active FROM authn.sessions WHERE id=$1`, sids[0]).Scan(&active); err != nil {
			t.Fatalf("in-tx session read: %v", err)
		}
		if active {
			t.Error("session still active inside the replay tx")
		}
		if err := tx.Rollback(e.ctx); err != nil {
			t.Fatalf("rollback: %v", err)
		}

		// Nothing survives: no deliver row, no skipped audit, no end audit,
		// and the session itself is back to active.
		if n := len(e.deliverPayloads(t)); n != 0 {
			t.Errorf("deliver rows after rollback = %d, want 0", n)
		}
		if n := e.auditCount(t, "authn.logout.skipped"); n != 0 {
			t.Errorf("skipped audits after rollback = %d, want 0", n)
		}
		if n := e.auditCount(t, "authn.session.ended"); n != 0 {
			t.Errorf("ended audits after rollback = %d, want 0", n)
		}
		if !e.sessionActive(t, sess) {
			t.Error("session end survived the rollback")
		}
	})

	t.Run("ctx without issuer slug writes nothing", func(t *testing.T) {
		e := newDeliverEnv(t)
		req, sess := e.login(t, "dlv-uri")
		e.exchange(t, req, "dlv-uri") // binds the session_clients membership (token.go)
		e.addMember(t, sess, "dlv-nourl")

		tx, tenant, err := e.st.begin(e.ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = tx.Rollback(e.ctx) }()

		// context.Background() carries no issuer slug (034a §3.6): log + skip.
		if err := e.st.appendLogoutDeliveries(context.Background(), tx, tenant,
			[]string{sess}, e.subject); err != nil {
			t.Fatalf("appendLogoutDeliveries (no slug): %v", err)
		}
		if err := tx.Rollback(e.ctx); err != nil {
			t.Fatalf("rollback: %v", err)
		}
		if n := len(e.deliverPayloads(t)); n != 0 {
			t.Errorf("deliver rows without a slug = %d, want 0", n)
		}
		if n := e.auditCount(t, "authn.logout.skipped"); n != 0 {
			t.Errorf("skipped audits without a slug = %d, want 0 (slug check precedes the loop)", n)
		}
	})
}

// newDeliverEnv is the I6 harness: a rotate env whose Storage carries the
// outbox appender (newRotateEnv's is nil) and one deliverable client — the
// other keeps an empty backchannel_logout_uri.
func newDeliverEnv(t *testing.T) *rotateEnv {
	t.Helper()
	e := newRotateEnv(t, "dlv-user", "dlv-uri", "dlv-nourl")
	audit := auditstore.NewStore(e.tenantPool)
	e.st = New(Config{AccessTokenTTL: 15 * time.Minute, RefreshTokenTTL: 720 * time.Hour},
		Deps{Pool: e.tenantPool, Audit: audit, Log: noopLogger(),
			Sessions: session.New(e.tenantPool, audit, nil, nil, nil),
			Outbox:   outbox.NewStore(e.sysPool)})
	if _, err := e.sysPool.Exec(e.ctx, `
		UPDATE authn.clients SET backchannel_logout_uri = 'https://rp.test/logout'
		WHERE tenant_id = $1 AND client_id = 'dlv-uri'`, e.tenant.ID); err != nil {
		t.Fatalf("set backchannel_logout_uri: %v", err)
	}
	return e
}

// addMember binds a second client to an existing session — the one-session,
// two-members shape I6 needs.
func (e *rotateEnv) addMember(t *testing.T, sessionID, clientID string) {
	t.Helper()
	if _, err := e.sysPool.Exec(e.ctx, `
		INSERT INTO authn.session_clients (tenant_id, region, session_id, client_id)
		VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
		e.tenant.ID, e.tenant.Region, sessionID, clientID); err != nil {
		t.Fatalf("add member %s: %v", clientID, err)
	}
}

// deliverPayloads reads this tenant's logout-deliver work rows through the
// owner pool (tenant_app holds INSERT only on authn.outbox).
func (e *rotateEnv) deliverPayloads(t *testing.T) []LogoutDelivery {
	t.Helper()
	rows, err := e.ownerPool.Query(e.ctx, `
		SELECT payload FROM authn.outbox
		WHERE tenant_id = $1 AND subject = 'authn.v1.logout.deliver'
		ORDER BY recorded_at, event_id`, e.tenant.ID)
	if err != nil {
		t.Fatalf("read deliver rows: %v", err)
	}
	defer rows.Close()
	var out []LogoutDelivery
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			t.Fatalf("scan deliver row: %v", err)
		}
		var d LogoutDelivery
		if err := json.Unmarshal(raw, &d); err != nil {
			t.Fatalf("unmarshal deliver payload: %v", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("deliver rows: %v", err)
	}
	return out
}

// latestAuditPayloadField reads one field of the newest audit payload for an
// action (owner pool — tenant_app has INSERT only on audit.audit_log).
func (e *rotateEnv) latestAuditPayloadField(t *testing.T, action, field string) string {
	t.Helper()
	var raw []byte
	if err := e.ownerPool.QueryRow(e.ctx, `
		SELECT payload FROM audit.audit_log
		WHERE tenant_id = $1 AND action = $2
		ORDER BY occurred_at DESC LIMIT 1`, e.tenant.ID, action).Scan(&raw); err != nil {
		t.Fatalf("read latest %s payload: %v", action, err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal %s payload: %v", action, err)
	}
	s, _ := m[field].(string)
	return s
}
