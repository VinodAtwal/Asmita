package opstorage

import (
	"context"
	"errors"
	"fmt"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/VinodAtwal/Asmita/libs/spi"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/token"
)

const clientColumns = `
	tenant_id, region, client_id, secret_hash, app_type, redirect_uris, post_logout_uris,
	grant_types, response_types, scopes, access_token_type, id_token_signed_alg, id_token_format,
	id_token_encrypted_alg, id_token_encryption_enc, userinfo_signed_alg, userinfo_encrypted_alg,
	userinfo_encryption_enc`

func scanClient(row pgx.Row) (clientRow, error) {
	var c clientRow
	err := row.Scan(
		&c.tenantID, &c.region, &c.clientID, &c.secretHash, &c.appType, &c.redirectURIs,
		&c.postLogoutURIs, &c.grantTypes, &c.responseTypes, &c.scopes, &c.accessTokenType,
		&c.idTokenSignedAlg, &c.idTokenFormat, &c.idTokenEncryptedAlg, &c.idTokenEncryptionEnc,
		&c.userinfoSignedAlg, &c.userinfoEncryptedAlg, &c.userinfoEncryptionEnc,
	)
	return c, err
}

func (s *Storage) loadClient(ctx context.Context, tx pgx.Tx, clientID string) (clientRow, error) {
	c, err := scanClient(tx.QueryRow(ctx, `
		SELECT `+clientColumns+` FROM authn.clients WHERE client_id = $1`, clientID))
	if errors.Is(err, pgx.ErrNoRows) {
		return clientRow{}, notFoundError{msg: "authn: client " + clientID + " not found"}
	}
	if err != nil {
		return clientRow{}, err
	}
	return c, nil
}

func (s *Storage) loadPolicy(ctx context.Context, tx pgx.Tx, tenantID string) (tenantPolicy, error) {
	var p tenantPolicy
	err := tx.QueryRow(ctx, `
		SELECT id_token_format, access_token_format, jws_algs, jwe_algs, jwe_encs
		FROM authn.tenant_token_policy WHERE tenant_id = $1`, tenantID).
		Scan(&p.idTokenFormat, &p.accessTokenFormat, &p.jwsAlgs, &p.jweAlgs, &p.jweEncs)
	if errors.Is(err, pgx.ErrNoRows) {
		// Fail closed (D017 §5.9): an unresolvable Effective plus no projection
		// row means the tenant's policy is unknown — never substitute the
		// broadest default.
		return tenantPolicy{}, errNoTenantPolicy
	}
	if err != nil {
		return tenantPolicy{}, err
	}
	return p, nil
}

func (c clientRow) policy() token.ClientPolicy {
	return token.ClientPolicy{
		AccessTokenType:       c.accessTokenType,
		IDTokenSignedAlg:      c.idTokenSignedAlg,
		IDTokenFormat:         c.idTokenFormat,
		IDTokenEncryptedAlg:   deref(c.idTokenEncryptedAlg),
		IDTokenEncryptionEnc:  deref(c.idTokenEncryptionEnc),
		UserinfoSignedAlg:     deref(c.userinfoSignedAlg),
		UserinfoEncryptedAlg:  deref(c.userinfoEncryptedAlg),
		UserinfoEncryptionEnc: deref(c.userinfoEncryptionEnc),
		Confidential:          c.confidential(),
	}
}

func (p tenantPolicy) policy() token.TenantPolicy {
	return token.TenantPolicy{
		JWSAlgs:           p.jwsAlgs,
		JWEAlgs:           p.jweAlgs,
		JWEEncs:           p.jweEncs,
		IDTokenFormat:     p.idTokenFormat,
		AccessTokenFormat: p.accessTokenFormat,
	}
}

// tenantPolicyFor resolves the tenant's token policy: the resolved Effective
// config when the resolution middleware placed it on the context (D017 §5.6
// D4-A), else the authn.tenant_token_policy projection (§016 §7.14 / §5.5(c)).
func (s *Storage) tenantPolicyFor(ctx context.Context, tx pgx.Tx, tenantID string) (token.TenantPolicy, error) {
	if eff, ok := tenantconfig.EffectiveFromContext(ctx); ok {
		return token.FromEffective(eff), nil
	}
	p, err := s.loadPolicy(ctx, tx, tenantID)
	if err != nil {
		return token.TenantPolicy{}, err
	}
	return p.policy(), nil
}

// ttl returns the tenant's effective token lifetime for key when the resolution
// middleware placed an Effective config on the context, else the deployment's
// configured fallback (D017 §5.6 D4-A).
func (s *Storage) ttl(ctx context.Context, key tenantconfig.Key, fallback time.Duration) time.Duration {
	if eff, ok := tenantconfig.EffectiveFromContext(ctx); ok {
		return token.TTLFromEffective(eff, key, fallback)
	}
	return fallback
}

// authorizableClient loads a client and enforces the tenant's token policy on
// it. Both the OP request path and the pre-signing algorithm hint use it, so a
// client the policy refuses can never reach token issuance (§7.14).
func (s *Storage) authorizableClient(ctx context.Context, tx pgx.Tx, clientID string) (clientRow, token.Format, error) {
	c, err := s.loadClient(ctx, tx, clientID)
	if err != nil {
		return clientRow{}, token.Format{}, err
	}
	policy, err := s.tenantPolicyFor(ctx, tx, c.tenantID)
	if err != nil {
		return clientRow{}, token.Format{}, err
	}
	format, err := token.Validate(policy, c.policy())
	if err != nil {
		return clientRow{}, token.Format{}, err
	}
	return c, format, nil
}

func (s *Storage) clientData(ctx context.Context, c clientRow) *clientData {
	return &clientData{
		clientRow:       c,
		loginURL:        loginURLFunc(s.login, issuer.SlugFromContext(ctx)),
		idTokenLifetime: s.cfg.IDTokenTTL,
		clockSkew:       s.cfg.ClockSkew,
	}
}

// ClientAlgHint resolves the id_token signing algorithm of a client named on a
// token request, so SigningKey can select the matching tenant key before the
// engine signs. A policy violation returns an error (fail closed).
func (s *Storage) ClientAlgHint(ctx context.Context, clientID string) (string, error) {
	tx, _, err := s.begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, format, err := s.authorizableClient(ctx, tx, clientID)
	if err != nil {
		return "", err
	}
	return format.IDTokenSignedAlg, tx.Commit(ctx)
}

func (s *Storage) GetClientByClientID(ctx context.Context, clientID string) (op.Client, error) {
	tx, _, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	c, _, err := s.authorizableClient(ctx, tx, clientID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.clientData(ctx, c), nil
}

func (s *Storage) AuthorizeClientIDSecret(ctx context.Context, clientID, clientSecret string) error {
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return oidc.ErrServerError().WithParent(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	deny := func(actor string) error {
		if auditErr := s.recordAudit(ctx, tx, tenant, "authn.client.auth_failed", actor, clientID, nil); auditErr != nil {
			return oidc.ErrServerError().WithParent(auditErr)
		}
		if err := tx.Commit(ctx); err != nil {
			return oidc.ErrServerError().WithParent(err)
		}
		return oidc.ErrInvalidClient()
	}

	c, err := s.loadClient(ctx, tx, clientID)
	if err != nil {
		return deny("")
	}
	if !c.hasSecret() {
		return deny("")
	}
	hasher, err := spi.DefaultHasher()
	if err != nil {
		return oidc.ErrServerError().WithParent(err)
	}
	ok, err := hasher.VerifyPassword(*c.secretHash, []byte(clientSecret))
	if err != nil {
		return deny("")
	}
	if !ok {
		return deny(clientID)
	}
	return tx.Commit(ctx)
}

func (s *Storage) GetKeyByIDAndClientID(_ context.Context, keyID, clientID string) (*jose.JSONWebKey, error) {
	return nil, notFoundError{msg: fmt.Sprintf("authn: client key %q for %q not found", keyID, clientID)}
}

// Client implements contract.ClientReader (032ed §4.2) with a NEW, narrow,
// read-only SELECT — not by widening clientColumns, which the OP's own client
// loading depends on. display_name is not in clientColumns; the column exists
// (000009_authn_signin_steps) and SignInState already reads it for consent copy.
func (s *Storage) Client(ctx context.Context, t tenancy.Tenant, clientID string) (contract.Client, error) {
	if clientID == "" {
		return contract.Client{}, contract.ErrClientNotFound
	}
	tx, err := tenancy.Begin(ctx, s.deps.Pool, t)
	if err != nil {
		return contract.Client{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var c contract.Client
	err = tx.QueryRow(ctx, `
SELECT client_id, COALESCE(display_name, ''), redirect_uris
  FROM authn.clients
 WHERE tenant_id = $1 AND client_id = $2`, t.ID, clientID).
		Scan(&c.ClientID, &c.DisplayName, &c.RedirectURIs)
	if errors.Is(err, pgx.ErrNoRows) {
		return contract.Client{}, contract.ErrClientNotFound
	}
	if err != nil {
		return contract.Client{}, err
	}
	return c, nil
}

var _ contract.ClientReader = (*Storage)(nil)
