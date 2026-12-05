// Package idempotency persists the per-(tenant, surface, key) idempotency
// record for admin mutations (012 §3.5). It is stateless and tx-based: Claim
// and Finish run on the caller's transaction so the claim row commits
// atomically with the business write + audit row (STRUCTURE rule 3).
//
// The store + request hash + sentinel live here at their second use (rule 10,
// 036a §3.6 D-idem); the per-module HTTP problem mapping stays module-owned.
package idempotency

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"github.com/jackc/pgx/v5"
)

// ErrKeyReuse is returned by Claim when the key already exists with a
// different request hash; callers map it to 409 idempotency_key_reuse.
var ErrKeyReuse = errors.New("idempotency: key reused with a different request")

// tableRe validates a schema-qualified table name before it is ever
// interpolated into SQL (036a §3.6 F6: never interpolate an unvalidated
// identifier).
var tableRe = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)

// Store is the tx-based idempotency persistence surface. The table name is
// fixed at construction and validated; every statement interpolates it.
type Store struct {
	table string
}

// New validates table (<schema>.<table>, lowercase ASCII) and returns the
// store. An invalid name is an error, never a statement.
func New(table string) (*Store, error) {
	if !tableRe.MatchString(table) {
		return nil, fmt.Errorf("idempotency: invalid table name %q (want <schema>.<table>)", table)
	}
	return &Store{table: table}, nil
}

// Replay is an existing, completed idempotency row read back for replay.
type Replay struct {
	Status int
	Body   []byte
}

// Claim inserts the in-progress row for (tenant, surface, key). claimed=true
// means the caller owns the write and must Finish it. claimed=false returns
// the existing row as a Replay; a row whose request hash differs from this
// request's is a contract violation and returns ErrKeyReuse (the hash compare
// lives here so no caller can skip it).
func (s *Store) Claim(ctx context.Context, tx pgx.Tx, tenantID, region, surface, key, hash string) (*Replay, bool, error) {
	var one int
	err := tx.QueryRow(ctx, fmt.Sprintf(`INSERT INTO %s
		(tenant_id, region, surface, key, request_hash)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (tenant_id, surface, key) DO NOTHING
		RETURNING 1`, s.table), tenantID, region, surface, key, hash).Scan(&one)
	if err == nil {
		return nil, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, false, fmt.Errorf("idempotency: claim: %w", err)
	}

	var existingHash string
	var status *int
	var body []byte
	err = tx.QueryRow(ctx, fmt.Sprintf(`SELECT request_hash, response_status, response_body
		FROM %s
		WHERE tenant_id = $1 AND surface = $2 AND key = $3
		FOR UPDATE`, s.table), tenantID, surface, key).Scan(&existingHash, &status, &body)
	if err != nil {
		return nil, false, fmt.Errorf("idempotency: read existing: %w", err)
	}
	if existingHash != hash {
		return nil, false, ErrKeyReuse
	}
	replay := &Replay{Body: body}
	if status != nil {
		replay.Status = *status
	}
	return replay, false, nil
}

// Finish records the cached response on the claimed row.
func (s *Store) Finish(ctx context.Context, tx pgx.Tx, tenantID, surface, key string, status int, body []byte) error {
	if _, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE %s
		SET response_status = $4, response_body = $5, updated_at = now()
		WHERE tenant_id = $1 AND surface = $2 AND key = $3`, s.table),
		tenantID, surface, key, status, body); err != nil {
		return fmt.Errorf("idempotency: finish: %w", err)
	}
	return nil
}

// RequestHash is SHA-256 over method \n path \n canonical-json(body); JSON key
// order and whitespace do not change it (012 §3.5).
func RequestHash(method, path string, body []byte) string {
	sum := sha256.Sum256([]byte(method + "\n" + path + "\n" + canonicalJSON(body)))
	return hex.EncodeToString(sum[:])
}

// canonicalJSON re-encodes body with sorted keys and no insignificant
// whitespace so hashes are stable across clients (012 §3.5). Invalid JSON is
// hashed as the trimmed input — the request will fail validation anyway.
func canonicalJSON(body []byte) string {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return ""
	}
	var v any
	if err := json.Unmarshal(trimmed, &v); err != nil {
		return string(trimmed)
	}
	out, err := json.Marshal(v)
	if err != nil {
		return string(trimmed)
	}
	return string(out)
}
