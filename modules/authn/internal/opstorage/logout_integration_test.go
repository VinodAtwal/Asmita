//go:build integration

package opstorage

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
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
