package credentials

import (
	"context"
	"errors"
	"fmt"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/spi"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/hasher"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/passwordpolicy"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store persists active credential hashes for users (D011 §3.4).
type Store struct {
	pool *pgxpool.Pool
}

// New wraps a tenant_app pool (RLS-enforced request path).
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// SetPassword opens its own tenant tx and delegates to SetPasswordTx.
func (s *Store) SetPassword(ctx context.Context, tenantID, region, userID string, plaintext []byte) error {
	tx, err := tenancy.Begin(ctx, s.pool, tenancy.Tenant{ID: tenantID, Region: region})
	if err != nil {
		return fmt.Errorf("credentials: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := s.SetPasswordTx(ctx, tx, tenantID, region, userID, plaintext); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("credentials: commit: %w", err)
	}
	return nil
}

// CheckPasswordPolicyTx evaluates the tenant's password policy on the CALLER's
// transaction and writes nothing (032ea §5 step 1a — Q17 A: the policy verdict
// must not depend on whether the address already exists). Deny-closed on the
// same terms as SetPasswordTx: a missing tenants row or an unparseable policy
// is a denial.
func (s *Store) CheckPasswordPolicyTx(ctx context.Context, tx pgx.Tx, tenantID string, plaintext []byte) error {
	policy, err := readPolicy(ctx, tx, tenantID)
	if err != nil {
		return err
	}
	if errs := policy.Validate(plaintext); len(errs) > 0 {
		return errs[0]
	}
	return nil
}

// readPolicy is the ONE read+parse of tenants.password_policy, shared by
// CheckPasswordPolicyTx and SetPasswordTx so the document is parsed in a
// single place (032ea §5 step 1a).
func readPolicy(ctx context.Context, tx pgx.Tx, tenantID string) (passwordpolicy.Policy, error) {
	var raw []byte
	err := tx.QueryRow(ctx, "SELECT password_policy FROM directory.tenants WHERE id = $1", tenantID).Scan(&raw)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return passwordpolicy.Policy{}, ErrNoTenant
	case err != nil:
		return passwordpolicy.Policy{}, fmt.Errorf("credentials: read policy: %w", err)
	}
	policy, err := passwordpolicy.Parse(raw)
	if err != nil {
		return passwordpolicy.Policy{}, fmt.Errorf("%w: %v", ErrInvalidPolicy, err)
	}
	return policy, nil
}

// SetPasswordTx enforces the tenant's password policy off the write path
// (deny-closed: an unparseable policy or a missing tenants row is a denial),
// then hashes via the registry default hasher and upserts the active 'password'
// credential — all on the CALLER's tx (D008 §3: one shared local tx, no own
// connection). Rotation overwrites the row in place — the superseded hash is
// gone, never retained (D008 §7.2 Q5). It zeroes plaintext after hashing (see
// the package zero-lease contract).
func (s *Store) SetPasswordTx(ctx context.Context, tx pgx.Tx, tenantID, region, userID string, plaintext []byte) error {
	if err := s.CheckPasswordPolicyTx(ctx, tx, tenantID, plaintext); err != nil {
		return err
	}

	h, err := spi.DefaultHasher()
	if err != nil {
		return fmt.Errorf("credentials: default hasher: %w", err)
	}
	enc, err := h.HashPassword(plaintext)
	if err != nil {
		return fmt.Errorf("credentials: hash: %w", err)
	}
	zero(plaintext)

	id, err := ids.New()
	if err != nil {
		return fmt.Errorf("credentials: mint id: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO directory.credentials
		(id, tenant_id, region, user_id, kind, phc_hash)
		VALUES ($1, $2, $3, $4, 'password', $5)
		ON CONFLICT (tenant_id, user_id, kind) DO UPDATE
		SET phc_hash = EXCLUDED.phc_hash, updated_at = now()`,
		id, tenantID, region, userID, enc); err != nil {
		return fmt.Errorf("credentials: upsert: %w", err)
	}
	return nil
}

// HasPasswordTx reports whether the subject has a password credential row on
// the CALLER's transaction. It reads presence only — never the hash — and is
// the source of AccountProfile.PasswordSet (032ea §4.3), which decides whether
// B3 offers "set a password" or "change password".
func (s *Store) HasPasswordTx(ctx context.Context, tx pgx.Tx, tenantID, userID string) (bool, error) {
	var exists bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM directory.credentials
		WHERE tenant_id = $1 AND user_id = $2 AND kind = 'password')`, tenantID, userID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("credentials: has password: %w", err)
	}
	return exists, nil
}

// Verify checks plaintext against the stored 'password' credential. The hash
// names its own algorithm; the store demuxes via spi.LookupHasher. A missing
// credential row is (false, ErrNoCredential) — a distinguishable branch ONLY
// so the login seam can timing-equalize it (032a §8 Q4); callers must map it
// to the same uniform outcome as a mismatch and never leak it. Parse/lookup/db
// errors are (false, err) — deny-closed, never "verified".
func (s *Store) Verify(ctx context.Context, tenantID, userID string, plaintext []byte) (bool, error) {
	tx, err := tenancy.Begin(ctx, s.pool, tenancy.Tenant{ID: tenantID})
	if err != nil {
		return false, fmt.Errorf("credentials: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var enc string
	err = tx.QueryRow(ctx, `SELECT phc_hash FROM directory.credentials
		WHERE tenant_id = $1 AND user_id = $2 AND kind = 'password'`, tenantID, userID).Scan(&enc)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return false, ErrNoCredential
	case err != nil:
		return false, fmt.Errorf("credentials: select: %w", err)
	}

	name, err := hasher.Algorithm(enc)
	if err != nil {
		return false, err
	}
	h, err := spi.LookupHasher(name)
	if err != nil {
		return false, err
	}
	return h.VerifyPassword(enc, plaintext)
}

// Remove deletes every credential row for the user. It is NOT called by the
// M1.5 delete path — that is a soft-delete only (012 §3.8/§105); Remove is
// reserved for the future hard-delete / tombstone operation.
func (s *Store) Remove(ctx context.Context, tenantID, userID string) error {
	tx, err := tenancy.Begin(ctx, s.pool, tenancy.Tenant{ID: tenantID})
	if err != nil {
		return fmt.Errorf("credentials: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx,
		"DELETE FROM directory.credentials WHERE tenant_id = $1 AND user_id = $2", tenantID, userID); err != nil {
		return fmt.Errorf("credentials: delete: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("credentials: commit: %w", err)
	}
	return nil
}

func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
