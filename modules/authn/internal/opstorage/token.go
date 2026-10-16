package opstorage

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/token"
)

// tokenRequestMeta is the subset of a token request M2.1 supports (auth code
// and refresh): both op.AuthRequest and op.RefreshTokenRequest satisfy it.
// Anything else (JWT profile, token exchange, client credentials) is refused.
type tokenRequestMeta interface {
	GetClientID() string
	GetAMR() []string
	GetAuthTime() time.Time
}

func metaOf(request op.TokenRequest) (tokenRequestMeta, error) {
	m, ok := request.(tokenRequestMeta)
	if !ok {
		return nil, oidc.ErrUnsupportedGrantType().WithDescription("grant not supported")
	}
	return m, nil
}

func newRefreshToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (s *Storage) CreateAccessToken(ctx context.Context, request op.TokenRequest) (string, time.Time, error) {
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	m, err := metaOf(request)
	if err != nil {
		return "", time.Time{}, err
	}
	id, expiration, err := s.insertAccessToken(ctx, tx, tenant, m, request, "authorization_code")
	if err != nil {
		return "", time.Time{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", time.Time{}, err
	}
	return id, expiration, nil
}

func (s *Storage) CreateAccessAndRefreshTokens(ctx context.Context, request op.TokenRequest, currentRefreshToken string) (string, string, time.Time, error) {
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return "", "", time.Time{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	m, err := metaOf(request)
	if err != nil {
		return "", "", time.Time{}, err
	}
	grant := "authorization_code"
	if currentRefreshToken != "" {
		grant = "refresh_token"
		if _, err := tx.Exec(ctx, `
			UPDATE authn.refresh_tokens SET revoked = true
			WHERE id = $1 AND NOT revoked`, currentRefreshToken); err != nil {
			return "", "", time.Time{}, err
		}
	}
	accessID, expiration, err := s.insertAccessToken(ctx, tx, tenant, m, request, grant)
	if err != nil {
		return "", "", time.Time{}, err
	}
	refresh, err := newRefreshToken()
	if err != nil {
		return "", "", time.Time{}, err
	}
	var parent *string
	if currentRefreshToken != "" {
		parent = &currentRefreshToken
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO authn.refresh_tokens
			(tenant_id, region, id, client_id, subject, auth_time, scopes, audience, amr, expiration, parent_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		tenant.ID, tenant.Region, refresh, m.GetClientID(), request.GetSubject(),
		m.GetAuthTime(), request.GetScopes(), request.GetAudience(), m.GetAMR(),
		s.now().Add(s.ttl(ctx, token.KeyRefreshTTL, s.cfg.RefreshTokenTTL)), parent); err != nil {
		return "", "", time.Time{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", "", time.Time{}, err
	}
	return accessID, refresh, expiration, nil
}

func (s *Storage) insertAccessToken(ctx context.Context, tx pgx.Tx, tenant tenancy.Tenant, m tokenRequestMeta, request op.TokenRequest, grant string) (string, time.Time, error) {
	id, err := ids.New()
	if err != nil {
		return "", time.Time{}, err
	}
	expiration := s.now().Add(s.ttl(ctx, token.KeyAccessTTL, s.cfg.AccessTokenTTL))
	if _, err := tx.Exec(ctx, `
		INSERT INTO authn.access_tokens
			(tenant_id, region, id, client_id, subject, scopes, audience, expiration)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		tenant.ID, tenant.Region, id, m.GetClientID(), request.GetSubject(),
		request.GetScopes(), request.GetAudience(), expiration); err != nil {
		return "", time.Time{}, err
	}
	payload, err := json.Marshal(map[string]any{
		"scopes": request.GetScopes(),
		"amr":    m.GetAMR(),
		"grant":  grant,
	})
	if err != nil {
		return "", time.Time{}, err
	}
	if err := s.recordAudit(ctx, tx, tenant, "authn.token.issued", m.GetClientID(), id, payload); err != nil {
		return "", time.Time{}, err
	}
	return id, expiration, nil
}

func (s *Storage) TokenRequestByRefreshToken(ctx context.Context, refreshToken string) (op.RefreshTokenRequest, error) {
	tx, _, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var r refreshTokenRow
	err = tx.QueryRow(ctx, `
		SELECT id, client_id, subject, auth_time, scopes, audience, amr, expiration
		FROM authn.refresh_tokens
		WHERE id = $1 AND NOT revoked AND expiration > now()`, refreshToken).
		Scan(&r.id, &r.clientID, &r.subject, &r.authTime, &r.scopes, &r.audience, &r.amr, &r.expiration)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, op.ErrInvalidRefreshToken
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Storage) GetRefreshTokenInfo(ctx context.Context, clientID string, token string) (string, string, error) {
	tx, _, err := s.begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var subject string
	err = tx.QueryRow(ctx, `
		SELECT subject FROM authn.refresh_tokens
		WHERE id = $1 AND client_id = $2 AND NOT revoked AND expiration > now()`,
		token, clientID).Scan(&subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", op.ErrInvalidRefreshToken
	}
	if err != nil {
		return "", "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", "", err
	}
	return subject, token, nil
}

// RevokeToken revokes an access or refresh token. An unknown token is a no-op
// (RFC 7009 §2.2: the endpoint responds 200 for an invalid token), and only a
// real revocation is audited.
func (s *Storage) RevokeToken(ctx context.Context, tokenOrTokenID, userID, clientID string) *oidc.Error {
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return oidc.ErrServerError().WithParent(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		UPDATE authn.access_tokens SET revoked = true
		WHERE id = $1 AND client_id = $2 AND NOT revoked
		  AND ($3 = '' OR subject = $3)`,
		tokenOrTokenID, clientID, userID)
	if err != nil {
		return oidc.ErrServerError().WithParent(err)
	}
	if tag.RowsAffected() == 0 {
		tag, err = tx.Exec(ctx, `
			UPDATE authn.refresh_tokens SET revoked = true
			WHERE id = $1 AND client_id = $2 AND NOT revoked`,
			tokenOrTokenID, clientID)
		if err != nil {
			return oidc.ErrServerError().WithParent(err)
		}
	}
	if tag.RowsAffected() > 0 {
		if err := s.recordAudit(ctx, tx, tenant, "authn.token.revoked", clientID, tokenOrTokenID, nil); err != nil {
			return oidc.ErrServerError().WithParent(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return oidc.ErrServerError().WithParent(err)
	}
	return nil
}

func (s *Storage) TerminateSession(context.Context, string, string) error { return nil }

// SetIntrospectionFromToken populates an introspection response for a live
// access token whose audience contains the calling client. Any other token is
// reported inactive by returning an error (the library then answers
// `active:false`).
func (s *Storage) SetIntrospectionFromToken(ctx context.Context, resp *oidc.IntrospectionResponse, tokenID, subject, clientID string) error {
	tx, _, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		rowClientID string
		scopes      []string
		audience    []string
		issuedAt    time.Time
		expiration  time.Time
	)
	err = tx.QueryRow(ctx, `
		SELECT client_id, scopes, audience, issued_at, expiration
		FROM authn.access_tokens
		WHERE id = $1 AND subject = $2 AND NOT revoked AND expiration > now()`,
		tokenID, subject).Scan(&rowClientID, &scopes, &audience, &issuedAt, &expiration)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFoundError{msg: "authn: token not found"}
	}
	if err != nil {
		return err
	}
	if !containsString(audience, clientID) {
		return notFoundError{msg: "authn: client not in token audience"}
	}
	resp.Subject = subject
	resp.ClientID = rowClientID
	resp.Scope = scopes
	resp.Audience = audience
	resp.IssuedAt = oidc.FromTime(issuedAt)
	resp.Expiration = oidc.FromTime(expiration)
	return tx.Commit(ctx)
}
