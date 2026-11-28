package opstorage

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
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
	sessionID, err := s.sessionIDFor(ctx, tx, request)
	if err != nil {
		return "", time.Time{}, err
	}
	id, expiration, err := s.insertAccessToken(ctx, tx, tenant, m, request, "authorization_code", sessionID)
	if err != nil {
		return "", time.Time{}, err
	}
	if err := s.linkGrant(ctx, tenant, tx, request, m.GetClientID(), sessionID, false); err != nil {
		return "", time.Time{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", time.Time{}, err
	}
	return id, expiration, nil
}

// CreateAccessAndRefreshTokens is the engine's rotate-on-use entry point
// (023b §7.4). A code grant issues the first token of a fresh family; a refresh
// grant classifies the presented token under a row lock and either issues a
// successor, rejects it as unusable, or — outside the grace window — erases the
// reuse and denies the grant. Serialization failures are retried
// 5/25/125 ms with jitter, then surfaced as ErrServerError so the client
// retries rather than reading a false invalid_grant (§7.9).
func (s *Storage) CreateAccessAndRefreshTokens(ctx context.Context, request op.TokenRequest, currentRefreshToken string) (string, string, time.Time, error) {
	if currentRefreshToken == "" {
		return s.createTokens(ctx, request, nil)
	}
	return retryRotation(func() (string, string, time.Time, error) {
		return s.createTokens(ctx, request, &currentRefreshToken)
	})
}

// retryRotation re-runs a rotation attempt that failed on a Postgres
// serialization or deadlock error, with 5/25/125 ms jittered backoff. Exhausted
// attempts surface as ErrServerError (HTTP 500) so the client retries; a
// serialization failure is never reported as invalid_grant, which would be a
// false reuse signal (023b §7.9).
func retryRotation(attempt func() (string, string, time.Time, error)) (string, string, time.Time, error) {
	var err error
	for i := 0; i < rotateRetries; i++ {
		if i > 0 {
			time.Sleep(rotateRetryDelay(i - 1))
		}
		var accessID, refreshID string
		var expiration time.Time
		accessID, refreshID, expiration, err = attempt()
		if err == nil || !isRetryableTx(err) {
			return accessID, refreshID, expiration, err
		}
	}
	return "", "", time.Time{}, oidc.ErrServerError().WithParent(err)
}

// sessionIDFor resolves the session a code exchange mints against (023a §7.8):
// the session bound to the presented auth request, NULL when the login pre-dates
// M2.2 or the grant is non-interactive. A refresh rotation inherits its parent's
// session_id instead (023b §7.4), so it never consults this.
func (s *Storage) sessionIDFor(ctx context.Context, tx pgx.Tx, request op.TokenRequest) (*string, error) {
	ar, ok := request.(op.AuthRequest)
	if !ok {
		return nil, nil
	}
	var sid *string
	err := tx.QueryRow(ctx, `SELECT session_id FROM authn.auth_requests WHERE id = $1`, ar.GetID()).Scan(&sid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return sid, nil
}

// linkGrant records the connected-app grant for an interactive exchange: a code
// exchange upserts the grant and the (session, client) membership, a refresh
// just touches last-used. Non-interactive requests (no auth request) are skipped.
func (s *Storage) linkGrant(ctx context.Context, tenant tenancy.Tenant, tx pgx.Tx, request op.TokenRequest, clientID string, sessionID *string, isRefresh bool) error {
	if s.deps.Sessions == nil {
		return errors.New("authn: session store not wired")
	}
	subject := request.GetSubject()
	if isRefresh {
		return s.deps.Sessions.TouchGrant(ctx, tx, subject, clientID)
	}
	if _, ok := request.(op.AuthRequest); !ok {
		return nil
	}
	sid := ""
	if sessionID != nil {
		sid = *sessionID
	}
	if err := s.deps.Sessions.UpsertGrant(ctx, tx, subject, clientID, sid, request.GetScopes()); err != nil {
		return err
	}
	if sid != "" {
		return s.deps.Sessions.UpsertClientMember(ctx, tx, sid, clientID)
	}
	return nil
}

func (s *Storage) insertAccessToken(ctx context.Context, tx pgx.Tx, tenant tenancy.Tenant, m tokenRequestMeta, request op.TokenRequest, grant string, sessionID *string) (string, time.Time, error) {
	id, err := ids.New()
	if err != nil {
		return "", time.Time{}, err
	}
	// The minted format decides both the stamped token_type and the TTL: JWT
	// access tokens are hard-capped at 5m (023d §7.2/§7.3).
	tokenType, ttl, err := s.accessTokenTTL(ctx, tx, tenant, m.GetClientID())
	if err != nil {
		return "", time.Time{}, err
	}
	expiration := s.now().Add(ttl)
	if _, err := tx.Exec(ctx, `
		INSERT INTO authn.access_tokens
			(tenant_id, region, id, client_id, subject, scopes, audience, expiration, session_id, token_type)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		tenant.ID, tenant.Region, id, m.GetClientID(), request.GetSubject(),
		request.GetScopes(), request.GetAudience(), expiration, sessionID, tokenType); err != nil {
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
	if err := s.recordMutation(ctx, tx, tenant, "authn.token.issued", m.GetClientID(), id,
		outbox.SubjectTokenIssued, payload); err != nil {
		return "", time.Time{}, err
	}
	return id, expiration, nil
}

// accessTokenTTL resolves the format and lifetime for a to-be-minted access
// token: opaque uses the tenant access TTL, JWT uses the (clamped) JWT TTL
// (023d §7.2). A tenant that has not opted into JWT can never mint one — the
// engine only asks for JWT after authorizableClient has accepted the client.
func (s *Storage) accessTokenTTL(ctx context.Context, tx pgx.Tx, tenant tenancy.Tenant, clientID string) (string, time.Duration, error) {
	var clientType string
	err := tx.QueryRow(ctx, `SELECT access_token_type FROM authn.clients WHERE client_id = $1`, clientID).Scan(&clientType)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, notFoundError{msg: "authn: client " + clientID + " not found"}
	}
	if err != nil {
		return "", 0, err
	}
	if !strings.EqualFold(clientType, "jwt") {
		return "opaque", s.ttl(ctx, token.KeyAccessTTL, s.cfg.AccessTokenTTL), nil
	}
	raw := s.ttl(ctx, token.KeyJWTAccessTTL, token.JWTAccessTTLMax)
	ttl, clamped := token.ClampJWTAccessTTL(raw)
	if clamped {
		s.deps.Log.Warn("authn: jwt_access_ttl clamped to cap",
			"client_id", clientID, "requested", raw.String(), "cap", token.JWTAccessTTLMax.String())
		if err := s.recordAudit(ctx, tx, tenant, "authn.token.policy_clamped", clientID, clientID,
			[]byte(`{"key":"authn.token.jwt_access_ttl"}`)); err != nil {
			return "", 0, err
		}
	}
	return "jwt", ttl, nil
}

// GetPrivateClaimsFromRequest implements op.CanGetPrivateClaimsFromRequest,
// which the engine reaches (exclusively, instead of GetPrivateClaimsFromScopes)
// when a JWT access token is minted. It adds only the session anchor `sid` — never
// a secret; `sub` is already a standard claim (023d §7.3).
func (s *Storage) GetPrivateClaimsFromRequest(ctx context.Context, req op.TokenRequest, _ []string) (map[string]any, error) {
	sid, err := s.sessionIDForAuthRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	if sid == "" {
		return map[string]any{}, nil
	}
	return map[string]any{"sid": sid}, nil
}

// TokenRequestByRefreshToken resolves the presented refresh token for the
// engine. The presented value is hashed first — only the sha256 hex id is ever
// stored (parent §5.4) — and the row must still be live: unrevoked, absolutely
// and idly unexpired, with a live session when it has one (023b §7.3). The
// `consumed_at` predicate is deliberately absent: classification of a
// superseded token belongs to the `FOR UPDATE` pass in classifyRefresh, and
// requiring an unconsumed row here would disable grace and reuse detection
// entirely (023b critic B1).
func (s *Storage) TokenRequestByRefreshToken(ctx context.Context, refreshToken string) (op.RefreshTokenRequest, error) {
	tx, _, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var r refreshTokenRow
	err = tx.QueryRow(ctx, `
		SELECT id, client_id, subject, auth_time, scopes, audience, amr, expiration, session_id
		FROM authn.refresh_tokens
		WHERE id = $1 AND NOT revoked
		  AND expiration > now()
		  AND (idle_expiration IS NULL OR idle_expiration > now())
		  AND (session_id IS NULL OR EXISTS (
		        SELECT 1 FROM authn.sessions s
		         WHERE s.tenant_id = refresh_tokens.tenant_id AND s.id = refresh_tokens.session_id
		           AND s.active AND s.expires_at > now() AND s.idle_expires_at > now()))`,
		hashRefreshToken(refreshToken)).
		Scan(&r.id, &r.clientID, &r.subject, &r.authTime, &r.scopes, &r.audience, &r.amr, &r.expiration, &r.sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, op.ErrInvalidRefreshToken
	}
	if err != nil {
		return nil, err
	}
	// Defence in depth: the engine also compares the stored client with the
	// authenticated one (op/token_refresh.go ValidateRefreshTokenRequest), but
	// only after this call returns; a ctx carrier lets us refuse earlier
	// (023b §7.6).
	if want, ok := requestClientID(ctx); ok && want != r.clientID {
		return nil, op.ErrInvalidRefreshToken
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &r, nil
}

// GetRefreshTokenInfo backs /revoke's refresh-token path. The presented value
// is hashed for the lookup and the hash is returned, so RevokeToken compares
// against the stored id (023b §7.6 / 023c §7.5 critic BL-1/B2).
func (s *Storage) GetRefreshTokenInfo(ctx context.Context, clientID string, token string) (string, string, error) {
	tx, _, err := s.begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	hash := hashRefreshToken(token)
	var subject string
	err = tx.QueryRow(ctx, `
		SELECT subject FROM authn.refresh_tokens
		WHERE id = $1 AND client_id = $2 AND NOT revoked AND expiration > now()`,
		hash, clientID).Scan(&subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", op.ErrInvalidRefreshToken
	}
	if err != nil {
		return "", "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", "", err
	}
	return subject, hash, nil
}

// RevokeToken revokes an access or refresh token (RFC 7009). An unknown token
// is a no-op — the endpoint still answers 200 (§2.2) — and only a real
// revocation is audited. The cascade is in the same transaction (023c §7.5,
// threat #8): revoking a refresh token also revokes the access tokens of the
// same (subject, client, session), and revoking a JWT access token denylists
// its jti so the already-issued JWT dies immediately (023d).
func (s *Storage) RevokeToken(ctx context.Context, tokenOrTokenID, userID, clientID string) *oidc.Error {
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return oidc.ErrServerError().WithParent(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Access token first: the engine may present either form.
	var accessSessionID *string
	var tokenType string
	err = tx.QueryRow(ctx, `
		SELECT session_id, token_type FROM authn.access_tokens
		WHERE id = $1 AND client_id = $2 AND NOT revoked
		  AND ($3 = '' OR subject = $3)`,
		tokenOrTokenID, clientID, userID).Scan(&accessSessionID, &tokenType)
	switch {
	case err == nil:
		// Denylist BEFORE the revocation update, or the `NOT revoked`
		// predicate would match nothing and a live JWT would outlive revocation
		// until exp (critic BL-2 of 023b, applied here too).
		if tokenType == "jwt" {
			if err := s.denylistSessionTokens(ctx, tx, tenant.ID, "revoked",
				"subject = $3 AND client_id = $4 AND id = $5",
				userID, clientID, tokenOrTokenID); err != nil {
				return oidc.ErrServerError().WithParent(err)
			}
		}
		if err := s.revokeAccessTokens(ctx, tx, tenant.ID,
			"subject = $2 AND client_id = $3 AND id = $4",
			userID, clientID, tokenOrTokenID); err != nil {
			return oidc.ErrServerError().WithParent(err)
		}
		if err := s.auditRevoked(ctx, tx, tenant, clientID, tokenOrTokenID); err != nil {
			return oidc.ErrServerError().WithParent(err)
		}
		return s.commitOr500(ctx, tx)
	case errors.Is(err, pgx.ErrNoRows):
		// fall through to the refresh path
	default:
		return oidc.ErrServerError().WithParent(err)
	}

	var refreshSessionID *string
	err = tx.QueryRow(ctx, `
		SELECT session_id FROM authn.refresh_tokens
		WHERE id = $1 AND client_id = $2 AND NOT revoked`,
		tokenOrTokenID, clientID).Scan(&refreshSessionID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// RFC 7009 §2.2: unknown token ⇒ 200, no audit row, nothing revoked.
		return s.commitOr500(ctx, tx)
	case err != nil:
		return oidc.ErrServerError().WithParent(err)
	}
	if err := revokeRefreshTokens(ctx, tx, tenant.ID,
		"id = $2 AND client_id = $3", tokenOrTokenID, clientID); err != nil {
		return oidc.ErrServerError().WithParent(err)
	}
	// Cascade: the grant's access tokens die with its refresh token, scoped to
	// the same session when one is bound (so a second session's grant on the
	// same client survives).
	if err := s.denylistSessionTokens(ctx, tx, tenant.ID, "revoked",
		"subject = $3 AND client_id = $4"+sessionCond(refreshSessionID),
		append([]any{userID, clientID}, sessionArg(refreshSessionID)...)...); err != nil {
		return oidc.ErrServerError().WithParent(err)
	}
	if err := s.revokeAccessTokens(ctx, tx, tenant.ID,
		"subject = $2 AND client_id = $3"+sessionCond2(refreshSessionID),
		append([]any{userID, clientID}, sessionArg(refreshSessionID)...)...); err != nil {
		return oidc.ErrServerError().WithParent(err)
	}
	if err := s.auditRevoked(ctx, tx, tenant, clientID, tokenOrTokenID); err != nil {
		return oidc.ErrServerError().WithParent(err)
	}
	return s.commitOr500(ctx, tx)
}

// sessionCond narrows a denylist cascade (cond placeholders start at $3) to
// one session; empty when the token is not session-bound.
func sessionCond(sessionID *string) string {
	if sessionID == nil {
		return ""
	}
	return " AND session_id = $5"
}

// sessionCond2 is sessionCond for the revoke helpers (placeholders start at $2).
func sessionCond2(sessionID *string) string {
	if sessionID == nil {
		return ""
	}
	return " AND session_id = $4"
}

func sessionArg(sessionID *string) []any {
	if sessionID == nil {
		return nil
	}
	return []any{*sessionID}
}

func (s *Storage) auditRevoked(ctx context.Context, tx pgx.Tx, tenant tenancy.Tenant, clientID, tokenID string) error {
	return s.recordMutation(ctx, tx, tenant, "authn.token.revoked", clientID, tokenID,
		outbox.SubjectTokenRevoked, nil)
}

func (s *Storage) commitOr500(ctx context.Context, tx pgx.Tx) *oidc.Error {
	if err := tx.Commit(ctx); err != nil {
		return oidc.ErrServerError().WithParent(err)
	}
	return nil
}

// SetIntrospectionFromToken populates an introspection response for a live
// access token whose audience contains the calling client. Any other token is
// reported inactive by returning an error (the library then answers
// `active:false`).
func (s *Storage) SetIntrospectionFromToken(ctx context.Context, resp *oidc.IntrospectionResponse, tokenID, subject, clientID string) error {
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Denylist first: a stateless JWT access token is revoked by its jti, not by
	// the row flag, and the engine resolves either format to this id (023d §7.4).
	if denied, err := isDenied(ctx, tx, tenant.ID, tokenID); err != nil {
		return err
	} else if denied {
		return notFoundError{msg: "authn: token denied"}
	}

	// Cache hit short-circuits the database read; the cached payload re-validates
	// subject and audience above, and the denylist check already ran (023d §7.5).
	if cached, ok := s.loadCachedIntrospection(ctx, tenant.ID, tokenID, subject, clientID); ok {
		resp.Subject = cached.Subject
		resp.ClientID = cached.ClientID
		resp.Scope = cached.Scopes
		resp.Audience = cached.Audience
		resp.IssuedAt = oidc.FromTime(cached.IssuedAt)
		resp.Expiration = oidc.FromTime(cached.Expiration)
		return nil
	}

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
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	s.storeIntrospection(ctx, tenant.ID, tokenID, cachedIntrospection{
		Subject:    subject,
		ClientID:   rowClientID,
		Scopes:     scopes,
		Audience:   audience,
		IssuedAt:   issuedAt,
		Expiration: expiration,
	})
	return nil
}
