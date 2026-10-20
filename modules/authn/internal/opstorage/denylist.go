// JWT access-token denylist enforcement (D023d §7.4). One lookup serves both
// introspection and userinfo because the engine resolves either token form to
// its id/jti before calling our storage methods, so a single check covers
// opaque (no-op) and JWT (bounded) revocation.
package opstorage

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// isDenied reports whether jti is on the tenant's denylist and still within its
// expiry window. An empty id is never denied; an opaque token's id is not a jti
// so the lookup finds no row — the denylist is a no-op for the opaque path,
// which is already governed by `revoked = true` (023d §7.4).
func isDenied(ctx context.Context, tx pgx.Tx, tenantID, jti string) (bool, error) {
	if jti == "" {
		return false, nil
	}
	var one int
	err := tx.QueryRow(ctx, `
		SELECT 1 FROM authn.jwt_denylist
		WHERE tenant_id = $1 AND jti = $2 AND expires_at > now()`,
		tenantID, jti).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
