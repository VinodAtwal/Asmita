// Revocation & logout containment (D023c §7.3/§7.5): ending a session, ending
// every session of a subject, and the RFC 7009 /revoke cascade all share one
// shape — denylist the JWT access tokens first, revoke the session's tokens,
// flip the session row — on the caller's transaction, so containment is durable
// before any commit or network I/O.
package opstorage

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// denylistSessionTokens inserts a jwt_denylist row for every live JWT access
// token matching cond. It MUST run before the matching access_tokens UPDATE:
// the predicate observes rows only while `NOT revoked` (023b critic BL-2).
// Only token_type='jwt' rows carry a meaningful jti — an opaque token's id is
// an encrypted blob, not a JWT id (critic M3).
func (s *Storage) denylistSessionTokens(ctx context.Context, tx pgx.Tx, tenantID, reason, cond string, args ...any) error {
	query := `
		INSERT INTO authn.jwt_denylist (tenant_id, region, jti, subject, expires_at, reason)
		SELECT tenant_id, region, id, subject, expiration, $2
		FROM authn.access_tokens
		WHERE tenant_id = $1 AND NOT revoked AND expiration > now()
		  AND token_type = 'jwt' AND ` + cond + `
		ON CONFLICT (tenant_id, jti) DO NOTHING
		RETURNING jti`
	rows, err := tx.Query(ctx, query, append([]any{tenantID, reason}, args...)...)
	if err != nil {
		return err
	}
	var jtis []string
	for rows.Next() {
		var jti string
		if err := rows.Scan(&jti); err != nil {
			rows.Close()
			return err
		}
		jtis = append(jtis, jti)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// Write-through invalidation of any cached introspection for these ids, before
	// the caller commits (fail-safe; 023d §7.5).
	s.dropIntrospection(ctx, tenantID, jtis)
	return nil
}

// revokeRefreshTokens revokes the live refresh tokens matching cond.
func revokeRefreshTokens(ctx context.Context, tx pgx.Tx, tenantID, cond string, args ...any) error {
	query := `UPDATE authn.refresh_tokens SET revoked = true
	          WHERE tenant_id = $1 AND NOT revoked AND ` + cond
	_, err := tx.Exec(ctx, query, append([]any{tenantID}, args...)...)
	return err
}

// revokeAccessTokens revokes the live access tokens matching cond and drops any
// cached introspection for them (023d §7.5).
func (s *Storage) revokeAccessTokens(ctx context.Context, tx pgx.Tx, tenantID, cond string, args ...any) error {
	query := `UPDATE authn.access_tokens SET revoked = true
	          WHERE tenant_id = $1 AND NOT revoked AND ` + cond + `
	          RETURNING id`
	rows, err := tx.Query(ctx, query, append([]any{tenantID}, args...)...)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	s.dropIntrospection(ctx, tenantID, ids)
	return nil
}

// endSessionTx ends ONE session and contains its tokens inside the caller's
// transaction. It never commits, audits the session end itself (the session
// store does that) or notifies: the caller owns the commit and the post-commit
// fan-out (023c §7.3).
func (s *Storage) endSessionTx(ctx context.Context, tx pgx.Tx, tenant tenancy.Tenant, sid, subject, reason string) error {
	if s.deps.Sessions == nil {
		return errors.New("authn: session store not wired")
	}
	if err := s.denylistSessionTokens(ctx, tx, tenant.ID, reason, "session_id = $3", sid); err != nil {
		return err
	}
	if err := revokeRefreshTokens(ctx, tx, tenant.ID, "session_id = $2", sid); err != nil {
		return err
	}
	if err := s.revokeAccessTokens(ctx, tx, tenant.ID, "session_id = $2", sid); err != nil {
		return err
	}
	return s.deps.Sessions.End(ctx, tx, sid, reason)
}

// endAllForSubjectTx is endSessionTx for every session of a subject: the same
// containment with `subject` predicates, followed by the store's bulk end. It
// returns the ended session ids so the caller can fan out after COMMIT.
func (s *Storage) endAllForSubjectTx(ctx context.Context, tx pgx.Tx, tenant tenancy.Tenant, subject, reason string) ([]string, error) {
	if s.deps.Sessions == nil {
		return nil, errors.New("authn: session store not wired")
	}
	if err := s.denylistSessionTokens(ctx, tx, tenant.ID, reason, "subject = $3", subject); err != nil {
		return nil, err
	}
	if err := revokeRefreshTokens(ctx, tx, tenant.ID, "subject = $2", subject); err != nil {
		return nil, err
	}
	if err := s.revokeAccessTokens(ctx, tx, tenant.ID, "subject = $2", subject); err != nil {
		return nil, err
	}
	return s.deps.Sessions.EndAllForSubject(ctx, tx, subject, reason)
}

// sidFromHint guards the nil *oidc.IDTokenClaims: ValidateEndSessionRequest only
// sets IDTokenHintClaims when an id_token_hint was presented (op/session.go:75-87).
func sidFromHint(c *oidc.IDTokenClaims) string {
	if c == nil {
		return ""
	}
	return c.SessionID
}

// TerminateSessionFromRequest implements op.CanTerminateSessionFromRequest: it
// ends the session named by the id_token_hint's sid — or, with no hint, every
// session of the user — and returns the redirect the engine already validated
// against the client's post_logout_redirect_uri allow-list (023c §7.3b).
func (s *Storage) TerminateSessionFromRequest(ctx context.Context, req *op.EndSessionRequest) (string, error) {
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var ended []string
	if sid := sidFromHint(req.IDTokenHintClaims); sid != "" {
		if err := s.endSessionTx(ctx, tx, tenant, sid, req.UserID, "logout"); err != nil {
			return "", err
		}
		ended = []string{sid}
	} else {
		if ended, err = s.endAllForSubjectTx(ctx, tx, tenant, req.UserID, "logout"); err != nil {
			return "", err
		}
	}
	payload, err := json.Marshal(map[string]any{"reason": "logout", "client_id": req.ClientID})
	if err != nil {
		return "", err
	}
	if err := s.recordAudit(ctx, tx, tenant, "authn.session.logout", req.ClientID, req.UserID, payload); err != nil {
		return "", err
	}
	if err := s.appendLogoutDeliveries(ctx, tx, tenant, ended, req.UserID); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return req.RedirectURI, nil
}

// TerminateSession is the engine's fallback when the richer request-aware
// interface is absent. It ends the user's sessions **for that client** (their
// session_clients membership) and is kept because the engine calls it first if
// TerminateSessionFromRequest is not wired (023c §7.3b).
func (s *Storage) TerminateSession(ctx context.Context, userID, clientID string) error {
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	sids, err := s.clientSessionIDs(ctx, tx, tenant.ID, userID, clientID)
	if err != nil {
		return err
	}
	for _, sid := range sids {
		if err := s.endSessionTx(ctx, tx, tenant, sid, userID, "logout"); err != nil {
			return err
		}
	}
	payload, err := json.Marshal(map[string]any{"reason": "logout", "client_id": clientID})
	if err != nil {
		return err
	}
	if err := s.recordAudit(ctx, tx, tenant, "authn.session.logout", clientID, userID, payload); err != nil {
		return err
	}
	if err := s.appendLogoutDeliveries(ctx, tx, tenant, sids, userID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return nil
}

// clientSessionIDs lists the sessions of a subject that carry a membership for
// clientID (the 023a session_clients join).
func (s *Storage) clientSessionIDs(ctx context.Context, tx pgx.Tx, tenantID, subject, clientID string) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT m.session_id FROM authn.session_clients m
		JOIN authn.sessions s ON s.tenant_id = m.tenant_id AND s.id = m.session_id
		WHERE m.tenant_id = $1 AND m.client_id = $2 AND s.subject = $3 AND s.active`,
		tenantID, clientID, subject)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var sid string
		if err := rows.Scan(&sid); err != nil {
			return nil, err
		}
		out = append(out, sid)
	}
	return out, rows.Err()
}

// LogoutTarget is one relying party registered for back-channel logout on a
// session (023c §7.4).
type LogoutTarget struct {
	ClientID string
	URI      string
}

// LogoutDelivery is the authn.v1.logout.deliver work-row payload (034a §3.6
// E10) — the executor's context, written by appendLogoutDeliveries and read by
// the provider's DeliverLogout. Work rows are never published and pair no
// audit row of their own (umbrella SH-D3 carve-out).
type LogoutDelivery struct {
	SessionID  string `json:"session_id"`
	ClientID   string `json:"client_id"`
	Subject    string `json:"subject"`
	TenantSlug string `json:"tenant_slug"`
}

// logoutTargetsTx mirrors LogoutTargets on the caller's tx — the same
// session_clients ⋈ clients join, so in-tx resolution sees exactly what the
// post-commit lookup saw before the outbox rework (034a §3.6).
func (s *Storage) logoutTargetsTx(ctx context.Context, tx pgx.Tx, sessionID string) ([]LogoutTarget, error) {
	tenant, err := s.tenant(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT c.client_id, COALESCE(c.backchannel_logout_uri, '')
		FROM authn.session_clients m
		JOIN authn.clients c ON c.tenant_id = m.tenant_id AND c.client_id = m.client_id
		WHERE m.tenant_id = $1 AND m.session_id = $2`,
		tenant.ID, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LogoutTarget
	for rows.Next() {
		var t LogoutTarget
		if err := rows.Scan(&t.ClientID, &t.URI); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// appendLogoutDeliveries replaces the post-commit notifySessionEnded call at
// all seven end sites; it runs BEFORE tx.Commit (034a §3.6). Per member: an
// empty back_channel_logout_uri gets the existing authn.logout.skipped
// {reason:"no_endpoint"} audit in-tx and no deliver row; anything else gets
// one SubjectLogoutDeliver work row. slug == "" (no issuer in ctx) ⇒ log +
// return nil — today's silent no-delivery, preserved.
func (s *Storage) appendLogoutDeliveries(ctx context.Context, tx pgx.Tx, t tenancy.Tenant,
	sessionIDs []string, subject string) error {
	if len(sessionIDs) == 0 {
		return nil
	}
	slug := issuer.SlugFromContext(ctx)
	if slug == "" {
		s.deps.Log.Warn("authn: no tenant slug in context; logout deliveries skipped",
			"session_count", len(sessionIDs))
		return nil
	}
	for _, sid := range sessionIDs {
		targets, err := s.logoutTargetsTx(ctx, tx, sid)
		if err != nil {
			return err
		}
		for _, target := range targets {
			if target.URI == "" {
				payload, err := json.Marshal(map[string]any{
					"client_id": target.ClientID, "sid": sid, "reason": "no_endpoint",
				})
				if err != nil {
					return err
				}
				if err := s.recordAudit(ctx, tx, t, "authn.logout.skipped", subject,
					target.ClientID, payload); err != nil {
					return err
				}
				continue
			}
			id, err := ids.New()
			if err != nil {
				return err
			}
			payload, err := json.Marshal(LogoutDelivery{
				SessionID: sid, ClientID: target.ClientID,
				Subject: subject, TenantSlug: slug,
			})
			if err != nil {
				return err
			}
			if s.deps.Outbox == nil {
				continue // nil posture (034a §3.3): audit above still written
			}
			if err := s.deps.Outbox.Append(ctx, tx, evbus.Event{
				ID:       id,
				Type:     outbox.SubjectLogoutDeliver,
				Source:   outbox.Source,
				CorrID:   gwycontract.RequestID(ctx),
				OpID:     gwycontract.OpID(ctx),
				TenantID: t.ID,
				Region:   t.Region,
				Payload:  payload,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// LogoutTargets lists every client member of a session, with its registered
// backchannel_logout_uri (empty when none). The fan-out audits the empty ones
// as skipped (023c §7.4/§8 #8).
func (s *Storage) LogoutTargets(ctx context.Context, sessionID string) ([]LogoutTarget, error) {
	tenant, err := s.tenant(ctx)
	if err != nil {
		return nil, err
	}
	tx, _, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT c.client_id, COALESCE(c.backchannel_logout_uri, '')
		FROM authn.session_clients m
		JOIN authn.clients c ON c.tenant_id = m.tenant_id AND c.client_id = m.client_id
		WHERE m.tenant_id = $1 AND m.session_id = $2`,
		tenant.ID, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LogoutTarget
	for rows.Next() {
		var t LogoutTarget
		if err := rows.Scan(&t.ClientID, &t.URI); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit(ctx)
}

// RecordAuthnAudit appends one authn audit row on its own transaction. It exists
// for the post-commit back-channel fan-out, which runs outside any transaction
// and must still leave durable evidence (023c §7.4).
func (s *Storage) RecordAuthnAudit(ctx context.Context, action, actor, entity string, payload []byte) error {
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.recordAudit(ctx, tx, tenant, action, actor, entity, payload); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
