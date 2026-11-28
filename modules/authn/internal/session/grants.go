package session

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
)

func (s *Store) ListGrants(ctx context.Context, subject string) ([]contract.GrantSummary, error) {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return nil, errors.New("session: tenant not in context")
	}
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// The app NAME (022b §B9's "app name" slot, 032ed §7 step 2): the grant's
	// client display_name travels with the row, so the page names the app and
	// falls back to the client_id only for an unnamed/deleted client.
	rows, err := tx.Query(ctx, `
SELECT g.client_id, COALESCE(g.scopes, '{}'), g.authorized_at, g.last_used_at, COALESCE(c.display_name, '')
FROM authn.grants g
LEFT JOIN authn.clients c ON c.tenant_id = g.tenant_id AND c.client_id = g.client_id
WHERE g.tenant_id=$1 AND g.subject=$2 AND g.revoked=false`, t.ID, subject)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []contract.GrantSummary
	for rows.Next() {
		var gs contract.GrantSummary
		var last *time.Time
		if err := rows.Scan(&gs.ClientID, &gs.Scopes, &gs.AuthorizedAt, &last, &gs.ClientName); err != nil {
			return nil, err
		}
		gs.LastUsedAt = last
		out = append(out, gs)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) UpsertGrant(ctx context.Context, tx pgx.Tx, subject, clientID, sessionID string, scopes []string) error {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return errors.New("session: tenant not in context")
	}
	id, err := ids.New()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
INSERT INTO authn.grants AS g (tenant_id, region, id, subject, client_id, session_id, scopes, authorized_at, last_used_at, revoked, revoked_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,now(),now(),false,NULL)
ON CONFLICT (tenant_id, subject, client_id) DO UPDATE SET
  scopes = (SELECT array_agg(DISTINCT x) FROM unnest(g.scopes || excluded.scopes) AS x),
  last_used_at = now(),
  session_id = COALESCE(NULLIF(excluded.session_id, ''), g.session_id),
  revoked = false,
  revoked_at = NULL`, t.ID, t.Region, id, subject, clientID, sessionID, scopes)
	return err
}

func (s *Store) TouchGrant(ctx context.Context, tx pgx.Tx, subject, clientID string) error {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return errors.New("session: tenant not in context")
	}
	_, err := tx.Exec(ctx, `UPDATE authn.grants SET last_used_at=now() WHERE tenant_id=$1 AND subject=$2 AND client_id=$3`, t.ID, subject, clientID)
	return err
}

func (s *Store) RevokeGrant(ctx context.Context, tx pgx.Tx, subject, clientID string) error {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return errors.New("session: tenant not in context")
	}
	_, err := tx.Exec(ctx, `UPDATE authn.grants SET revoked=true, revoked_at=now() WHERE tenant_id=$1 AND subject=$2 AND client_id=$3`, t.ID, subject, clientID)
	if err != nil {
		return err
	}
	entry, err := s.newEntry(ctx, t, subject, "authn.grant.revoked", clientID)
	if err != nil {
		return err
	}
	if err := s.audit.RecordAudit(ctx, tx, entry); err != nil {
		return err
	}
	return s.appendEvent(ctx, tx, t, entry, outbox.SubjectGrantRevoked)
}

// GrantCovers reports whether the tenant's unrevoked grant for (subject,
// client) already grants every scope in want. No row, a revoked grant or any
// read error returns false with nil/false respectively — consent is the safe
// default (032c D8).
func (s *Store) GrantCovers(ctx context.Context, subject, clientID string, want []string) (bool, error) {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return false, errors.New("session: tenant not in context")
	}
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var scopes []string
	err = tx.QueryRow(ctx, `
SELECT scopes FROM authn.grants
 WHERE tenant_id = $1 AND subject = $2 AND client_id = $3 AND revoked = false`,
		t.ID, subject, clientID).Scan(&scopes)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	have := make(map[string]bool, len(scopes))
	for _, sc := range scopes {
		have[sc] = true
	}
	for _, sc := range want {
		if !have[sc] {
			return false, nil
		}
	}
	return true, nil
}
