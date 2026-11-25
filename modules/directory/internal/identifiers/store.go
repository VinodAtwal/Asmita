package identifiers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store persists typed login identifiers for users (D011 §3.5).
type Store struct {
	pool *pgxpool.Pool
}

// New wraps a tenant_app pool (RLS-enforced request path).
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Ensure inserts (or no-ops) the identifier for userID. It is idempotent per
// user per type: re-ensuring the same normalized value is a success and leaves
// the existing row (including its verified flag) untouched. A value held by a
// different user is ErrIdentifierTaken; a different username for a user who
// already has one is ErrUsernameAlreadySet (Ensure never overwrites). One
// documented exception (032a §8 Q3): re-ensuring a pre-existing '@'-username
// returns ErrUsernameAtSign before the idempotent no-op — no writer creates or
// re-touches such rows; reads (Lookup) stay permissive. Ensure opens its own
// tenant tx and delegates to EnsureTx, retrying once on a true race of the
// normalized value (UNIQUE backstop).
func (s *Store) Ensure(ctx context.Context, tenantID, region, userID, typ, raw string, verified bool) error {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		tx, err := tenancy.Begin(ctx, s.pool, tenancy.Tenant{ID: tenantID, Region: region})
		if err != nil {
			return fmt.Errorf("identifiers: begin: %w", err)
		}
		lastErr = s.EnsureTx(ctx, tx, tenantID, region, userID, typ, raw, verified)
		if lastErr == nil {
			if err := tx.Commit(ctx); err != nil {
				return fmt.Errorf("identifiers: commit: %w", err)
			}
			return nil
		}
		_ = tx.Rollback(ctx)
		var pgErr *pgconn.PgError
		if errors.As(lastErr, &pgErr) && pgErr.Code == "23505" {
			switch pgErr.ConstraintName {
			case "identifiers_unique":
				if attempt == 0 {
					continue // true race on the normalized value: retry once
				}
			case "ux_identifiers_one_verified_username", "ux_identifiers_one_pending_username":
				return ErrUsernameAlreadySet // invariant, not a value race
			}
		}
		return lastErr
	}
	return lastErr
}

// EnsureTx inserts (or no-ops) the identifier on the CALLER's tx (D008 §3). It
// is idempotent per user per type: re-ensuring the same normalized value is a
// success and leaves the existing row (including its verified flag) untouched.
// A value held by a different user is ErrIdentifierTaken; a different username
// for a user who already has one is ErrUsernameAlreadySet (Ensure never
// overwrites). A true value race returns the pgErr 23505 (constraint
// identifiers_unique) to the caller.
func (s *Store) EnsureTx(ctx context.Context, tx pgx.Tx, tenantID, region, userID, typ, raw string, verified bool) error {
	normalized, err := NormalizeIdentifier(typ, raw)
	if err != nil {
		return err
	}
	if typ == "username" && strings.ContainsRune(normalized, '@') {
		return ErrUsernameAtSign // §8 Q3: writes only — reads of existing rows stay permissive
	}

	// (3a) value pre-check: same user = idempotent no-op; other user = taken.
	var existingUser string
	err = tx.QueryRow(ctx, `SELECT user_id::text FROM directory.identifiers
		WHERE tenant_id = $1 AND type = $2 AND normalized_value = $3`,
		tenantID, typ, normalized).Scan(&existingUser)
	switch {
	case err == nil:
		if existingUser == userID {
			return nil
		}
		return ErrIdentifierTaken
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("identifiers: pre-check value: %w", err)
	}

	// (3b) username one-per-user invariant (only for username).
	if typ == "username" {
		var existingID string
		err = tx.QueryRow(ctx, `SELECT id::text FROM directory.identifiers
			WHERE tenant_id = $1 AND user_id = $2 AND type = 'username'`,
			tenantID, userID).Scan(&existingID)
		switch {
		case err == nil:
			return ErrUsernameAlreadySet
		case !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("identifiers: pre-check username: %w", err)
		}
	}

	// (4) insert.
	id, err := ids.New()
	if err != nil {
		return fmt.Errorf("identifiers: mint id: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO directory.identifiers
		(id, tenant_id, region, user_id, type, value, normalized_value, verified)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, tenantID, region, userID, typ, raw, normalized, verified); err != nil {
		return fmt.Errorf("identifiers: insert: %w", err)
	}
	return nil
}

// AddPendingTx inserts a NEW unverified identifier for userID on the CALLER's
// tx, replacing any existing unverified row of the same type (032ec B4: one
// pending change per type, the same shape email already had). The verified row
// of that type is left alone — it stays the live login identifier until the
// change is confirmed. A value held by ANY user (including this one) is
// ErrIdentifierTaken: re-adding the value you already have is not a change.
func (s *Store) AddPendingTx(ctx context.Context, tx pgx.Tx, tenantID, region, userID, typ, raw string) error {
	normalized, err := NormalizeIdentifier(typ, raw)
	if err != nil {
		return err
	}
	if typ == "username" && strings.ContainsRune(normalized, '@') {
		return ErrUsernameAtSign
	}

	var existingUser string
	err = tx.QueryRow(ctx, `SELECT user_id::text FROM directory.identifiers
		WHERE tenant_id = $1 AND type = $2 AND normalized_value = $3`,
		tenantID, typ, normalized).Scan(&existingUser)
	switch {
	case err == nil:
		return ErrIdentifierTaken
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("identifiers: pre-check value: %w", err)
	}

	if _, err := tx.Exec(ctx, `DELETE FROM directory.identifiers
		WHERE tenant_id = $1 AND user_id = $2 AND type = $3 AND NOT verified`,
		tenantID, userID, typ); err != nil {
		return fmt.Errorf("identifiers: clear pending: %w", err)
	}

	id, err := ids.New()
	if err != nil {
		return fmt.Errorf("identifiers: mint id: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO directory.identifiers
		(id, tenant_id, region, user_id, type, value, normalized_value, verified)
		VALUES ($1, $2, $3, $4, $5, $6, $7, false)`,
		id, tenantID, region, userID, typ, raw, normalized); err != nil {
		return fmt.Errorf("identifiers: insert pending: %w", err)
	}
	return nil
}

// PromoteTx applies the pending change for userID on the CALLER's tx: the
// unverified row becomes verified and the previously verified row of the same
// type is deleted. It returns the newly promoted value and the value that was
// removed ("" when the type had none — a first email, say). ErrNoPending means
// there is no unverified row of that type, so a double submit cannot delete a
// second identifier.
func (s *Store) PromoteTx(ctx context.Context, tx pgx.Tx, tenantID, userID, typ string) (promoted, removed string, err error) {
	var pendingID string
	err = tx.QueryRow(ctx, `SELECT id::text FROM directory.identifiers
		WHERE tenant_id = $1 AND user_id = $2 AND type = $3 AND NOT verified
		FOR UPDATE`, tenantID, userID, typ).Scan(&pendingID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", "", ErrNoPending
	case err != nil:
		return "", "", fmt.Errorf("identifiers: pending lookup: %w", err)
	}

	err = tx.QueryRow(ctx, `SELECT value FROM directory.identifiers
		WHERE tenant_id = $1 AND user_id = $2 AND type = $3 AND verified
		FOR UPDATE`, tenantID, userID, typ).Scan(&removed)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		removed = ""
	case err != nil:
		return "", "", fmt.Errorf("identifiers: verified lookup: %w", err)
	}

	if removed != "" {
		if _, err := tx.Exec(ctx, `DELETE FROM directory.identifiers
			WHERE tenant_id = $1 AND user_id = $2 AND type = $3 AND verified`,
			tenantID, userID, typ); err != nil {
			return "", "", fmt.Errorf("identifiers: delete verified: %w", err)
		}
	}

	if err := tx.QueryRow(ctx, `UPDATE directory.identifiers SET verified = true
		WHERE tenant_id = $1 AND id = $2 RETURNING value`,
		tenantID, pendingID).Scan(&promoted); err != nil {
		return "", "", fmt.Errorf("identifiers: promote: %w", err)
	}
	return promoted, removed, nil
}

// Remove deletes the identifier row for userID (un-set email-as-identifier; not
// wired to an M1.5 endpoint). It rejects typ='username': the username is
// always-on and non-removable (G3).
func (s *Store) Remove(ctx context.Context, tenantID, userID, typ string) error {
	if typ == "username" {
		return ErrUsernameProtected
	}
	tx, err := tenancy.Begin(ctx, s.pool, tenancy.Tenant{ID: tenantID})
	if err != nil {
		return fmt.Errorf("identifiers: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DELETE FROM directory.identifiers
		WHERE tenant_id = $1 AND user_id = $2 AND type = $3`, tenantID, userID, typ); err != nil {
		return fmt.Errorf("identifiers: delete: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("identifiers: commit: %w", err)
	}
	return nil
}

// RemoveAll releases every identifier for the user. It is the ONLY path that
// releases a username. It is NOT called by the M1.5 delete path — that is a
// soft-delete (`status='deleted'`, 012 §3.8/§105) which leaves the username
// taken; RemoveAll is reserved for the future hard-delete / reuse-after-tombstone
// operation.
func (s *Store) RemoveAll(ctx context.Context, tenantID, userID string) error {
	tx, err := tenancy.Begin(ctx, s.pool, tenancy.Tenant{ID: tenantID})
	if err != nil {
		return fmt.Errorf("identifiers: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx,
		"DELETE FROM directory.identifiers WHERE tenant_id = $1 AND user_id = $2", tenantID, userID); err != nil {
		return fmt.Errorf("identifiers: delete all: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("identifiers: commit: %w", err)
	}
	return nil
}

// Row is one identifier as the self-service account page renders it (032ea §4.3).
type Row struct {
	Type     string
	Value    string
	Verified bool
}

// ListTx returns the subject's identifier rows on the CALLER's transaction,
// ordered so the account page is stable across reloads.
func (s *Store) ListTx(ctx context.Context, tx pgx.Tx, tenantID, userID string) ([]Row, error) {
	rows, err := tx.Query(ctx, `SELECT type, value, verified FROM directory.identifiers
		WHERE tenant_id = $1 AND user_id = $2 ORDER BY type, value`, tenantID, userID)
	if err != nil {
		return nil, fmt.Errorf("identifiers: list: %w", err)
	}
	defer rows.Close()
	var out []Row
	for rows.Next() {
		var r Row
		if err := rows.Scan(&r.Type, &r.Value, &r.Verified); err != nil {
			return nil, fmt.Errorf("identifiers: scan: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("identifiers: list: %w", err)
	}
	return out, nil
}

// Lookup maps a raw identifier to a user ID (M2 login), exact-matching on the
// NORMALIZED value. It returns (_, false, nil) when no row exists.
func (s *Store) Lookup(ctx context.Context, tenantID, typ, raw string) (string, bool, error) {
	normalized, err := NormalizeIdentifier(typ, raw)
	if err != nil {
		return "", false, err
	}
	tx, err := tenancy.Begin(ctx, s.pool, tenancy.Tenant{ID: tenantID})
	if err != nil {
		return "", false, fmt.Errorf("identifiers: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var userID string
	err = tx.QueryRow(ctx, `SELECT user_id::text FROM directory.identifiers
		WHERE tenant_id = $1 AND type = $2 AND normalized_value = $3`,
		tenantID, typ, normalized).Scan(&userID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", false, nil
	case err != nil:
		return "", false, fmt.Errorf("identifiers: lookup: %w", err)
	}
	return userID, true, nil
}

// EnabledTypesTx reads tenants.login_policy on the CALLER's transaction and
// resolves the enabled identifier types (deny-closed defaults, same rules as
// EnabledTypes).
func (s *Store) EnabledTypesTx(ctx context.Context, tx pgx.Tx, tenantID string) (map[string]bool, error) {
	var raw json.RawMessage
	if err := tx.QueryRow(ctx,
		`SELECT login_policy FROM directory.tenants WHERE id = $1`, tenantID).Scan(&raw); err != nil {
		return nil, fmt.Errorf("identifiers: login policy: %w", err)
	}
	return EnabledTypes(raw)
}

// EnabledTypes reads the tenants.login_policy document (deny-closed): a missing
// key or {} yields the default {"username":true}; a type string outside the
// table's CHECK set {"username","email","phone"} is rejected; a non-object body
// is an error.
func EnabledTypes(raw json.RawMessage) (map[string]bool, error) {
	allowed := map[string]bool{"username": true, "email": true, "phone": true}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, fmt.Errorf("%w: login policy is not a JSON object", ErrInvalidIdentifier)
	}
	v, ok := fields["enabled_identifier_types"]
	if !ok {
		return map[string]bool{"username": true}, nil
	}
	var types []string
	if err := json.Unmarshal(v, &types); err != nil {
		return nil, fmt.Errorf("%w: enabled_identifier_types: %v", ErrInvalidIdentifier, err)
	}
	out := map[string]bool{}
	for _, t := range types {
		if !allowed[t] {
			return nil, fmt.Errorf("%w: unknown enabled identifier type %q", ErrInvalidIdentifier, t)
		}
		out[t] = true
	}
	if len(out) == 0 {
		return map[string]bool{"username": true}, nil
	}
	return out, nil
}
