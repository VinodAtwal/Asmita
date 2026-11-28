// User/admin revocation operations behind the M2.5 session & connected-apps
// pages (D023c §7.6). Each op owns one transaction: containment, audit, the
// in-tx logout-deliver rows (034a §3.6), commit. The subject always comes from
// the verified session context — never from request input — and every write is
// RLS-scoped to the caller's tenant.
package opstorage

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
)

var (
	_ contract.SessionWriter = writer{}
	_ contract.GlobalRevoker = writer{}
)

// SessionWriter returns the revocation surface the M2.5 pages consume.
func (s *Storage) SessionWriter() contract.SessionWriter { return writer{s: s} }

// GlobalRevoker returns the subject-wide revocation seam reserved for the
// future global-token-revocation endpoint (023c §7.6). Nothing calls it over
// HTTP in M2.2; the default implementation is the `all_user` eraser body.
func (s *Storage) GlobalRevoker() contract.GlobalRevoker { return writer{s: s} }

// writer implements the revocation contract over the authn schema.
type writer struct{ s *Storage }

// Revoke ends ONE session of the subject and contains its tokens in the same
// transaction. A session id owned by someone else is a no-op plus an audit row —
// it is never ended (critic B4 / attack vector #4).
func (w writer) Revoke(ctx context.Context, subject, sessionID string) error {
	s := w.s
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	owned, err := s.ownedSession(ctx, tx, tenant, sessionID, subject)
	if err != nil {
		return err
	}
	if !owned {
		return s.auditRevokeNoop(ctx, tx, tenant, "session", sessionID, subject)
	}
	if err := s.endSessionTx(ctx, tx, tenant, sessionID, subject, "revoked"); err != nil {
		return err
	}
	if err := s.appendLogoutDeliveries(ctx, tx, tenant, []string{sessionID}, subject); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RevokeAllOthers ends every other session of the subject, keeping the current
// one live, and revokes the tokens those sessions carried.
func (w writer) RevokeAllOthers(ctx context.Context, subject, currentSessionID string) error {
	s := w.s
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	others, err := s.otherSessionIDs(ctx, tx, tenant.ID, subject, currentSessionID)
	if err != nil {
		return err
	}
	if len(others) > 0 {
		// Denylist first (critic BL-2): the SELECT must see live rows.
		if err := s.denylistSessionTokens(ctx, tx, tenant.ID, "revoked", "session_id = ANY($3)", others); err != nil {
			return err
		}
		if err := revokeRefreshTokens(ctx, tx, tenant.ID, "session_id = ANY($2)", others); err != nil {
			return err
		}
		if err := s.revokeAccessTokens(ctx, tx, tenant.ID, "session_id = ANY($2)", others); err != nil {
			return err
		}
	}
	if _, err := s.deps.Sessions.EndOtherSessions(ctx, tx, subject, currentSessionID, "revoked"); err != nil {
		return err
	}
	if err := s.appendLogoutDeliveries(ctx, tx, tenant, others, subject); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RevokeGrant revokes the subject's grant on one client: the grant row, every
// token the (subject, client) pair holds, and the client's membership in every
// session so a later logout no longer notifies it (023c §7.6).
func (w writer) RevokeGrant(ctx context.Context, subject, clientID string) error {
	s := w.s
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := s.deps.Sessions.RevokeGrant(ctx, tx, subject, clientID); err != nil {
		return err
	}
	if err := s.denylistSessionTokens(ctx, tx, tenant.ID, "revoked",
		"subject = $3 AND client_id = $4", subject, clientID); err != nil {
		return err
	}
	if err := revokeRefreshTokens(ctx, tx, tenant.ID,
		"subject = $2 AND client_id = $3", subject, clientID); err != nil {
		return err
	}
	if err := s.revokeAccessTokens(ctx, tx, tenant.ID,
		"subject = $2 AND client_id = $3", subject, clientID); err != nil {
		return err
	}
	sids, err := s.memberSessionIDs(ctx, tx, tenant.ID, subject)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM authn.session_clients
		WHERE tenant_id = $1 AND client_id = $2
		  AND session_id IN (SELECT id FROM authn.sessions
		                      WHERE tenant_id = $1 AND subject = $3)`,
		tenant.ID, clientID, subject); err != nil {
		return err
	}
	// After the DELETE, before commit: in-tx resolution sees the same rows the
	// post-commit lookup saw (the membership is already gone on this tx too).
	if err := s.appendLogoutDeliveries(ctx, tx, tenant, sids, subject); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RevokeAllForSubject is the subject-wide containment: every session and every
// token goes, in one transaction (023c §7.6, GlobalRevoker default).
func (w writer) RevokeAllForSubject(ctx context.Context, subject string) error {
	s := w.s
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	ended, err := s.endAllForSubjectTx(ctx, tx, tenant, subject, "revoked")
	if err != nil {
		return err
	}
	if err := s.appendLogoutDeliveries(ctx, tx, tenant, ended, subject); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ownedSession reports whether the session exists for this subject in this
// tenant. A mismatched or missing id is simply "not owned" — RLS already
// prevents a cross-tenant read, so this only has to catch a same-tenant id
// belonging to someone else.
func (s *Storage) ownedSession(ctx context.Context, tx pgx.Tx, tenant tenancy.Tenant, sessionID, subject string) (bool, error) {
	var found bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM authn.sessions
		               WHERE tenant_id = $1 AND id = $2 AND subject = $3)`,
		tenant.ID, sessionID, subject).Scan(&found)
	return found, err
}

// otherSessionIDs lists a subject's active sessions except keepID.
func (s *Storage) otherSessionIDs(ctx context.Context, tx pgx.Tx, tenantID, subject, keepID string) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT id FROM authn.sessions
		WHERE tenant_id = $1 AND subject = $2 AND active AND id <> $3`,
		tenantID, subject, keepID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanIDs(rows)
}

// memberSessionIDs lists a subject's sessions, for the in-tx deliver rows.
func (s *Storage) memberSessionIDs(ctx context.Context, tx pgx.Tx, tenantID, subject string) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT id FROM authn.sessions WHERE tenant_id = $1 AND subject = $2`,
		tenantID, subject)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanIDs(rows)
}

func scanIDs(rows pgx.Rows) ([]string, error) {
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// auditRevokeNoop records a refused revocation attempt. It commits: the attempt
// is a fact worth keeping even though nothing was revoked.
func (s *Storage) auditRevokeNoop(ctx context.Context, tx pgx.Tx, tenant tenancy.Tenant, kind, id, subject string) error {
	payload, err := json.Marshal(map[string]any{"kind": kind, "id": id, "subject": subject})
	if err != nil {
		return err
	}
	if err := s.recordAudit(ctx, tx, tenant, "authn.session.revoke_denied", subject, id, payload); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
