package opstorage

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/saml"
)

// PostgresTracker is the SAML request tracker over authn.auth_requests — the
// package that already owns every other read/write of that table (D031 D2).
type PostgresTracker struct {
	deps Deps
}

// Tracker returns the SAML request tracker bound to this storage.
func (s *Storage) Tracker() *PostgresTracker {
	return &PostgresTracker{deps: s.deps}
}

// NewPostgresTracker returns a tracker over the storage deps.
func NewPostgresTracker(d Deps) *PostgresTracker {
	return &PostgresTracker{deps: d}
}

// Begin binds the SAML request ID, the opaque RelayState handle and the IdP
// entity ID to the pending authorization request. A request that is missing,
// expired or already done cannot be attributed — fail closed.
func (s *PostgresTracker) Begin(ctx context.Context, t tenancy.Tenant, authRequestID, samlRequestID, relayState, idpEntityID string) error {
	tx, err := tenancy.Begin(ctx, s.deps.Pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		UPDATE authn.auth_requests
		SET saml_request_id = $3, saml_relay_state = $4, saml_issuer = $5
		WHERE tenant_id = $1 AND id = $2 AND NOT done AND expires_at > now()`,
		t.ID, authRequestID, samlRequestID, relayState, idpEntityID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return saml.ErrNoPendingRequest
	}
	return tx.Commit(ctx)
}

// Claim atomically consumes the RelayState handle (one-time) and returns the
// auth request it belongs to plus the SAML request ID it must answer. This runs
// before any assertion parsing, so a replay never reaches identity work.
func (s *PostgresTracker) Claim(ctx context.Context, t tenancy.Tenant, relayState string) (authRequestID, samlRequestID string, err error) {
	tx, err := tenancy.Begin(ctx, s.deps.Pool, t)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var requestID *string
	err = tx.QueryRow(ctx, `
		UPDATE authn.auth_requests
		SET saml_consumed_at = now()
		WHERE tenant_id = $1 AND saml_relay_state = $2
		  AND saml_consumed_at IS NULL AND NOT done AND expires_at > now()
		RETURNING id, saml_request_id`,
		t.ID, relayState).Scan(&authRequestID, &requestID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", saml.ErrNoPendingRequest
	}
	if err != nil {
		return "", "", err
	}
	if requestID != nil {
		samlRequestID = *requestID
	}
	if err := tx.Commit(ctx); err != nil {
		return "", "", err
	}
	return authRequestID, samlRequestID, nil
}
