package opstorage

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/VinodAtwal/Asmita/modules/authn/contract"
)

// SetUserinfoFromScopes fills the id_token with standard claims only (D016
// §7.4): the subject is mandatory — the engine calls this even after stripping
// profile/email scopes and then copies the result onto the token via
// SetUserInfo, so leaving it empty would blank the id_token `sub`. Profile and
// email claims are served by /userinfo via SetUserinfoFromToken.
func (s *Storage) SetUserinfoFromScopes(_ context.Context, userinfo *oidc.UserInfo, subject, _ string, _ []string) error {
	userinfo.Subject = subject
	return nil
}

// SetUserinfoFromToken answers /userinfo for a live, unrevoked access token.
func (s *Storage) SetUserinfoFromToken(ctx context.Context, userinfo *oidc.UserInfo, tokenID, subject, _ string) error {
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	scopes, err := liveTokenScopes(ctx, tx, tenant.ID, tokenID, subject)
	if err != nil {
		return err
	}
	claims, err := s.deps.Claims.Claims(ctx, tenant.ID, subject, scopes)
	if err != nil {
		return err
	}
	applyClaims(userinfo, subject, claims, scopes)
	return tx.Commit(ctx)
}

// GetPrivateClaimsFromScopes is the engine's fallback private-claims source,
// used only when the private-claims hook is invoked with a nil request. The JWT
// access-token path does not reach it: the engine calls
// CanGetPrivateClaimsFromRequest (implemented below) *instead* when a request is
// present, and it strips profile/email from the scopes it hands over
// (op/token.go, removeUserinfoScopes) — so a JWT access token carries `sub`
// (standard) and `sid` (session anchor), never PII. 023d §7.3 (critic mn-5).
func (s *Storage) GetPrivateClaimsFromScopes(ctx context.Context, userID, _ string, scopes []string) (map[string]any, error) {
	tenant, err := s.tenant(ctx)
	if err != nil {
		return nil, err
	}
	claims, err := s.deps.Claims.Claims(ctx, tenant.ID, userID, scopes)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"sub": userID}
	if containsString(scopes, oidc.ScopeProfile) {
		if claims.Name != "" {
			out["name"] = claims.Name
		}
	}
	if containsString(scopes, oidc.ScopeEmail) {
		if claims.Email != "" {
			out["email"] = claims.Email
		}
		out["email_verified"] = claims.EmailVerified
	}
	return out, nil
}

// ValidateJWTProfileScopes is the client-assertion path; M2.1 issues no
// assertion-bound tokens, so the requested scopes pass through unchanged.
func (s *Storage) ValidateJWTProfileScopes(_ context.Context, _ string, scopes []string) ([]string, error) {
	return scopes, nil
}

func liveTokenScopes(ctx context.Context, tx pgx.Tx, tenantID, tokenID, subject string) ([]string, error) {
	// The denylist guards the JWT path; an opaque id is not a jti, so this is a
	// no-op row miss for the opaque default (023d §7.4).
	if denied, err := isDenied(ctx, tx, tenantID, tokenID); err != nil {
		return nil, err
	} else if denied {
		return nil, notFoundError{msg: "authn: token denied"}
	}
	var scopes []string
	err := tx.QueryRow(ctx, `
		SELECT scopes FROM authn.access_tokens
		WHERE id = $1 AND subject = $2 AND NOT revoked AND expiration > now()`,
		tokenID, subject).Scan(&scopes)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notFoundError{msg: "authn: token not found"}
	}
	if err != nil {
		return nil, err
	}
	return scopes, nil
}

func applyClaims(userinfo *oidc.UserInfo, subject string, claims contract.UserInfo, scopes []string) {
	userinfo.Subject = subject
	if containsString(scopes, oidc.ScopeProfile) {
		userinfo.Name = claims.Name
	}
	if containsString(scopes, oidc.ScopeEmail) {
		userinfo.Email = claims.Email
		userinfo.EmailVerified = oidc.Bool(claims.EmailVerified)
	}
}
