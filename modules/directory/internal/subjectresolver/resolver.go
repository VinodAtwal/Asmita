// Package subjectresolver implements the directory's subject-key lookup: the
// generic "which user does this external identity belong to?" resolution that
// the SAML SP (M2.6), SCIM (M4) and the legacy importers (M4.5) consume
// through directory/contract.UserResolver.
//
// The trust rule is enforced HERE, in the directory that owns the users: only
// directory-controlled identity is searched — the canonical email, the login
// identifiers and the admin-owned app_metadata. The user-editable
// user_metadata is never searched; a match there would let a user claim
// another user's identity by editing their own profile.
package subjectresolver

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/identifiers"
)

// Resolver resolves a user by subject key over the tenant pool (RLS-scoped).
type Resolver struct {
	pool *pgxpool.Pool
	ids  *identifiers.Store
}

// New returns a resolver over the tenant request pool.
func New(pool *pgxpool.Pool) *Resolver {
	return &Resolver{pool: pool, ids: identifiers.New(pool)}
}

// ResolveBySubjectKey resolves the tenant's user by subject key.
//
//	"email"   → the login identifier when the tenant has one (normalised, and
//	            unique per tenant by the identifiers constraint), else the
//	            canonical email on directory.users (exact match)
//	"username", "phone" → the login identifiers (normalised)
//	any other key        → the admin-owned app_metadata attribute
//
// It returns contract.ErrUserNotFound when nothing matches — a miss is never
// an error the caller may distinguish from a failure (the SAML surface maps
// both to the same generic rejection).
func (r *Resolver) ResolveBySubjectKey(ctx context.Context, tenantID, key, value string) (string, error) {
	if tenantID == "" {
		return "", contract.ErrUserNotFound
	}
	switch key {
	case "email":
		// The identifier first: it is normalised and unique per tenant, so
		// the match is unambiguous. The canonical email is the fallback for
		// the tenants whose users carry no email identifier; it is matched
		// EXACTLY, so two users differing only in case can never shadow one
		// another.
		subject, ok, err := r.ids.Lookup(ctx, tenantID, "email", value)
		switch {
		case err == nil && ok:
			return subject, nil
		case err == nil:
			// no identifier row — fall through to the canonical email
		case errors.Is(err, identifiers.ErrInvalidIdentifier):
			// A malformed value is a miss, not a failure: the caller must
			// not be able to tell "the IdP sent nonsense" from "no such
			// user".
		default:
			return "", err
		}
		return r.byCanonicalEmail(ctx, tenantID, value)
	case "username", "phone":
		subject, ok, err := r.ids.Lookup(ctx, tenantID, key, value)
		if err != nil {
			if errors.Is(err, identifiers.ErrInvalidIdentifier) {
				return "", contract.ErrUserNotFound
			}
			return "", err
		}
		if !ok {
			return "", contract.ErrUserNotFound
		}
		return subject, nil
	default:
		return r.byAppAttribute(ctx, tenantID, key, value)
	}
}

func (r *Resolver) byCanonicalEmail(ctx context.Context, tenantID, email string) (string, error) {
	tx, err := tenancy.Begin(ctx, r.pool, tenancy.Tenant{ID: tenantID})
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var subject string
	err = tx.QueryRow(ctx, `
		SELECT id::text FROM directory.users
		WHERE tenant_id = $1 AND email = $2 AND status <> 'deleted'
		LIMIT 1`, tenantID, email).Scan(&subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", contract.ErrUserNotFound
	}
	if err != nil {
		return "", fmt.Errorf("subjectresolver: canonical email: %w", err)
	}
	return subject, tx.Commit(ctx)
}

// byAppAttribute resolves an admin-owned app_metadata attribute. The value is
// compared as text (`->>`), so a numeric or boolean attribute still matches
// the string an IdP sent.
func (r *Resolver) byAppAttribute(ctx context.Context, tenantID, key, value string) (string, error) {
	tx, err := tenancy.Begin(ctx, r.pool, tenancy.Tenant{ID: tenantID})
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var subject string
	err = tx.QueryRow(ctx, `
		SELECT id::text FROM directory.users
		WHERE tenant_id = $1 AND app_metadata->>$2 = $3 AND status <> 'deleted'
		LIMIT 1`, tenantID, key, value).Scan(&subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", contract.ErrUserNotFound
	}
	if err != nil {
		return "", fmt.Errorf("subjectresolver: app attribute: %w", err)
	}
	return subject, tx.Commit(ctx)
}
