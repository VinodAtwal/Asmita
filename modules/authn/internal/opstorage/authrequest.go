package opstorage

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

const (
	authRequestTTL = 30 * time.Minute
	authCodeTTL    = 5 * time.Minute
)

const authRequestColumns = `
	id, client_id, subject, scopes, response_type, redirect_uri, state, nonce,
	code_challenge, code_challenge_method, prompt, max_age, amr, acr, auth_time, done,
	COALESCE(session_id, '') AS session_id`

func scanAuthRequest(row pgx.Row) (*authRequestRow, error) {
	var a authRequestRow
	var maxAge *int32
	err := row.Scan(
		&a.id, &a.clientID, &a.subject, &a.scopes, &a.responseType, &a.redirectURI, &a.state,
		&a.nonce, &a.codeChallenge, &a.codeChallengeMethod, &a.prompt, &maxAge, &a.amr, &a.acr,
		&a.authTime, &a.done, &a.sessionID,
	)
	if err != nil {
		return nil, err
	}
	a.maxAge = maxAge
	return &a, nil
}

func (s *Storage) authRequestByID(ctx context.Context, tx pgx.Tx, id string) (*authRequestRow, error) {
	a, err := scanAuthRequest(tx.QueryRow(ctx, `
		SELECT `+authRequestColumns+` FROM authn.auth_requests
		WHERE id = $1 AND expires_at > now()`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notFoundError{msg: "authn: auth request not found", authReq: true}
	}
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (s *Storage) AuthRequestByID(ctx context.Context, id string) (op.AuthRequest, error) {
	tx, _, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	a, err := s.authRequestByID(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return a, nil
}

// CreateAuthRequest is the pre-store policy authority (§7.6a): it re-checks the
// client, redirect URI, scopes, response type and PKCE against the stored
// client row before persisting, so no request reaches login without passing it.
func (s *Storage) CreateAuthRequest(ctx context.Context, authReq *oidc.AuthRequest, userID string) (op.AuthRequest, error) {
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	client, _, err := s.authorizableClient(ctx, tx, authReq.ClientID)
	if err != nil {
		return nil, oidc.ErrInvalidRequest().WithDescription("unknown client").WithParent(err)
	}
	if !containsString(client.redirectURIs, authReq.RedirectURI) {
		return nil, oidc.ErrInvalidRequestRedirectURI().WithDescription("redirect_uri not registered")
	}
	if !containsString(client.responseTypes, string(authReq.ResponseType)) {
		return nil, oidc.ErrUnauthorizedClient().WithDescription("response_type not allowed for client")
	}
	if len(authReq.Scopes) == 0 {
		return nil, oidc.ErrInvalidRequest().WithDescription("scope is required")
	}
	for _, scope := range authReq.Scopes {
		if !containsString(client.scopes, scope) {
			return nil, oidc.ErrInvalidScope().WithDescription("scope not allowed for client")
		}
	}
	if err := validatePKCE(authReq, client); err != nil {
		return nil, err
	}
	if slices.Contains(authReq.Prompt, "none") {
		if len(authReq.Prompt) > 1 {
			return nil, oidc.ErrInvalidRequest().WithDescription("prompt=none must not be combined with other values")
		}
		return nil, oidc.ErrLoginRequired().WithDescription("no interactive authentication is available without an existing session")
	}

	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	row := &authRequestRow{
		id:                  id,
		clientID:            authReq.ClientID,
		scopes:              authReq.Scopes,
		responseType:        string(authReq.ResponseType),
		redirectURI:         authReq.RedirectURI,
		codeChallenge:       optString(authReq.CodeChallenge),
		codeChallengeMethod: optString(string(authReq.CodeChallengeMethod)),
		prompt:              optString(strings.Join(authReq.Prompt, " ")),
	}
	if userID != "" {
		row.subject = &userID
	}
	if authReq.State != "" {
		row.state = &authReq.State
	}
	if authReq.Nonce != "" {
		row.nonce = &authReq.Nonce
	}
	if v := strings.Join(authReq.ACRValues, " "); v != "" {
		row.acr = &v
	}
	if authReq.MaxAge != nil {
		maxAge := int32(*authReq.MaxAge)
		row.maxAge = &maxAge
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO authn.auth_requests
			(tenant_id, region, id, client_id, subject, scopes, response_type, redirect_uri,
			 state, nonce, code_challenge, code_challenge_method, prompt, max_age, acr, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		tenant.ID, tenant.Region, row.id, row.clientID, row.subject, row.scopes, row.responseType,
		row.redirectURI, row.state, row.nonce, row.codeChallenge, row.codeChallengeMethod, row.prompt,
		row.maxAge, row.acr, s.now().Add(authRequestTTL)); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return row, nil
}

// validatePKCE enforces S256 for every client and requires a challenge for a
// public client (no secret): a plain or absent challenge is refused (§8 #9).
func validatePKCE(authReq *oidc.AuthRequest, client clientRow) error {
	method := authReq.CodeChallengeMethod
	if authReq.CodeChallenge != "" && method == "" {
		method = oidc.CodeChallengeMethodPlain
	}
	if authReq.CodeChallenge != "" && method != oidc.CodeChallengeMethodS256 {
		return oidc.ErrInvalidRequest().WithDescription("code_challenge_method must be S256")
	}
	if !client.hasSecret() && authReq.CodeChallenge == "" {
		return oidc.ErrInvalidRequest().WithDescription("PKCE required")
	}
	return nil
}

// AuthRequestByCode atomically claims the code (single use, unexpired) and
// returns the request it belongs to, so a replayed code can never be exchanged
// twice.
func (s *Storage) AuthRequestByCode(ctx context.Context, code string) (op.AuthRequest, error) {
	tx, _, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var authRequestID string
	err = tx.QueryRow(ctx, `
		UPDATE authn.auth_codes SET used = true
		WHERE code = $1 AND NOT used AND expires_at > now()
		RETURNING auth_request_id`, code).Scan(&authRequestID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notFoundError{msg: "authn: auth code not found"}
	}
	if err != nil {
		return nil, err
	}
	a, err := s.authRequestByID(ctx, tx, authRequestID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return a, nil
}

func (s *Storage) SaveAuthCode(ctx context.Context, authRequestID, code string) error {
	tx, _, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		INSERT INTO authn.auth_codes
			(tenant_id, region, code, auth_request_id, client_id, subject, expires_at)
		SELECT tenant_id, region, $2, id, client_id, COALESCE(subject, ''), $3
		FROM authn.auth_requests WHERE id = $1 AND expires_at > now()`,
		authRequestID, code, s.now().Add(authCodeTTL))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return notFoundError{msg: "authn: auth request not found", authReq: true}
	}
	return tx.Commit(ctx)
}

// IsPending reports whether id is a live pending authorization request for the
// tenant (026c §8.1 #4): it satisfies the ceremony flow's AuthRequestChecker seam
// without exposing the auth-request store. It uses the same liveness predicate as
// SetAuthRequestAuthorized (unexpired and not yet done).
func (s *Storage) IsPending(ctx context.Context, tenant tenancy.Tenant, id string) (bool, error) {
	if tenant.ID == "" {
		var ok bool
		if tenant, ok = issuer.TenantFromContext(ctx); !ok {
			return false, errNoTenant
		}
	}
	tx, err := tenancy.Begin(ctx, s.deps.Pool, tenant)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var exists bool
	err = tx.QueryRow(ctx, `
SELECT EXISTS (
  SELECT 1 FROM authn.auth_requests
  WHERE id = $1 AND expires_at > now() AND NOT done
)`, id).Scan(&exists)
	if err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return exists, nil
}

func (s *Storage) DeleteAuthRequest(ctx context.Context, id string) error {
	tx, _, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM authn.auth_requests WHERE id = $1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetAuthRequestAuthorized is our login handler's contract point (§7.6a): it
// records who authenticated and with which factors, so the library copies
// subject/amr/acr/auth_time onto the code and tokens. It is not part of
// op.Storage — the library's own AuthRequest is read-only.
//
// Since M2.2 it also mints the session (023a §7.8): the session row, its device
// row, the `auth_requests` link, and the `authn.session.created` audit row are
// one transaction. A login-time session-creation failure is fail-closed — the
// request is not completed (no session ⇒ no tokens) and a
// `authn.session.create_failed` audit row is recorded out-of-band.
//
// Since M2.3 the AAL is passed explicitly (`026` §8.1 #3, amending 023a §7.8):
// WebAuthn's `amr` always has two elements, so deriving AAL from `len(amr)`
// would record aal=2 for a UP-only passkey and defeat D7. `acr` also lands on
// the session now.
func (s *Storage) SetAuthRequestAuthorized(ctx context.Context, tenant tenancy.Tenant, id, subject string, amr []string, acr string, aal int, authTime time.Time, device session.SessionInput) (session.Session, error) {
	if tenant.ID == "" {
		var ok bool
		if tenant, ok = issuer.TenantFromContext(ctx); !ok {
			return session.Session{}, errNoTenant
		}
	}
	if s.deps.Sessions == nil {
		return session.Session{}, errors.New("authn: session store not wired")
	}
	tx, err := tenancy.Begin(ctx, s.deps.Pool, tenant)
	if err != nil {
		return session.Session{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if amr == nil {
		amr = []string{}
	}
	if aal == 0 {
		aal = 1
	}
	// ClientID comes from the auth request row (the engine's pending request is
	// read-only); needed to bind the session to its initiating client.
	var clientID string
	err = tx.QueryRow(ctx, `
		SELECT client_id FROM authn.auth_requests
		WHERE id = $1 AND expires_at > now() AND NOT done`, id).Scan(&clientID)
	if errors.Is(err, pgx.ErrNoRows) {
		return session.Session{}, notFoundError{msg: "authn: auth request not found", authReq: true}
	}
	if err != nil {
		return session.Session{}, err
	}

	sess, err := s.deps.Sessions.Create(ctx, tx, session.NewSession{
		Subject:    subject,
		AMR:        amr,
		AAL:        aal,
		ACR:        acr,
		AuthMethod: primaryAMR(amr),
		ClientID:   clientID,
		Device:     device.Device,
		UAHash:     device.UAHash,
		IP:         device.IP,
		Location:   device.Location,
	})
	if err != nil {
		s.recordCreateFailed(ctx, tenant, id, clientID)
		return session.Session{}, err
	}

	tag, err := tx.Exec(ctx, `
		UPDATE authn.auth_requests
		SET subject = $2, amr = $3, acr = NULLIF($4, ''), auth_time = $5, done = true, session_id = $6,
		    step = 'done', identifier = NULL, method = NULL, last_error_code = NULL
		WHERE id = $1 AND expires_at > now() AND NOT done`,
		id, subject, amr, acr, authTime, sess.ID)
	if err != nil {
		return session.Session{}, err
	}
	if tag.RowsAffected() == 0 {
		return session.Session{}, notFoundError{msg: "authn: auth request not found", authReq: true}
	}
	// 034b §3.1 (Q-B1=A): ONE funnel for every login path — the success audit
	// and the paired authn.v1.login.succeeded fact ride this transaction
	// (rule 3, SH-D2). All four callers are logins (consent finalize, WebAuthn,
	// SAML ACS, login stub); reauth/step-up and registration never reach here.
	payload, _ := json.Marshal(map[string]any{
		"client_id": clientID, "amr": amr, "aal": aal, "acr": acr,
	})
	if err := s.recordMutation(ctx, tx, tenant, "authn.login.succeeded",
		subject, sess.ID, outbox.SubjectLoginSucceeded, payload); err != nil {
		return session.Session{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return session.Session{}, err
	}
	return sess, nil
}

// recordCreateFailed appends the fail-closed audit row on its own transaction so
// it survives the rollback of the failed login tx (023a §7.8).
func (s *Storage) recordCreateFailed(ctx context.Context, tenant tenancy.Tenant, authRequestID, clientID string) {
	tx, err := tenancy.Begin(ctx, s.deps.Pool, tenant)
	if err != nil {
		s.deps.Log.ErrorContext(ctx, "authn: could not record session create failure", slog.Any("error", err))
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.recordAudit(ctx, tx, tenant, "authn.session.create_failed", clientID, authRequestID, nil); err != nil {
		s.deps.Log.ErrorContext(ctx, "authn: could not record session create failure", slog.Any("error", err))
		return
	}
	if err := tx.Commit(ctx); err != nil {
		s.deps.Log.ErrorContext(ctx, "authn: could not commit session create failure audit", slog.Any("error", err))
	}
}

// primaryAMR is the session's auth-method discriminator: the first method.
// An EMPTY amr stays empty (032ea §8 Q12 = A) — a registration that proved no
// factor must never be stamped "pwd", and the column accepts ” (it is NOT
// NULL, migrations/000002_authn_sessions.up.sql:18).
func primaryAMR(amr []string) string {
	if len(amr) == 0 {
		return ""
	}
	return amr[0]
}

func optString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func containsString(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
