// Package idempotencystore persists the per-(tenant, surface, key) idempotency
// record for the directory admin mutations (012 §3.5). It is stateless and
// tx-based: Claim/Finish run on the caller's transaction so the claim row
// commits atomically with the business write + audit row (STRUCTURE rule 3).
package idempotencystore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Store is the tx-based idempotency persistence surface.
type Store struct{}

func New() *Store { return &Store{} }

// Stored is an existing idempotency row read back for replay.
type Stored struct {
	RequestHash    string
	ResponseStatus int
	ResponseBody   json.RawMessage
}

// Claim inserts the in-progress row for (tenant, surface, key). inserted=true
// means the caller owns the write and must finish it. inserted=false means a
// row already existed (the request is a replay) and is returned.
func (s *Store) Claim(ctx context.Context, tx pgx.Tx, tenantID, region, surface, key, hash string) (Stored, bool, error) {
	var one int
	err := tx.QueryRow(ctx, `INSERT INTO directory.idempotency_keys
		(tenant_id, region, surface, key, request_hash)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (tenant_id, surface, key) DO NOTHING
		RETURNING 1`, tenantID, region, surface, key, hash).Scan(&one)
	if err == nil {
		return Stored{}, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Stored{}, false, fmt.Errorf("idempotency: claim: %w", err)
	}

	var st Stored
	var status *int
	var body []byte
	err = tx.QueryRow(ctx, `SELECT request_hash, response_status, response_body
		FROM directory.idempotency_keys
		WHERE tenant_id = $1 AND surface = $2 AND key = $3
		FOR UPDATE`, tenantID, surface, key).Scan(&st.RequestHash, &status, &body)
	if err != nil {
		return Stored{}, false, fmt.Errorf("idempotency: read existing: %w", err)
	}
	if status != nil {
		st.ResponseStatus = *status
	}
	st.ResponseBody = body
	return st, false, nil
}

// Finish records the cached response on the claimed row.
func (s *Store) Finish(ctx context.Context, tx pgx.Tx, tenantID, surface, key string, status int, body json.RawMessage) error {
	if _, err := tx.Exec(ctx, `UPDATE directory.idempotency_keys
		SET response_status = $4, response_body = $5, updated_at = now()
		WHERE tenant_id = $1 AND surface = $2 AND key = $3`,
		tenantID, surface, key, status, body); err != nil {
		return fmt.Errorf("idempotency: finish: %w", err)
	}
	return nil
}
