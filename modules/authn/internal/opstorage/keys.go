package opstorage

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/keystore"
)

// SigningKey returns the tenant's active key for the algorithm the current
// token request needs (carried in ctx by the provider interceptor), falling
// back to the single active key. No active key ⇒ fail closed.
func (s *Storage) SigningKey(ctx context.Context) (op.SigningKey, error) {
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		kid, alg, sealed string
	)
	err = tx.QueryRow(ctx, `
		SELECT kid, algorithm, private_jwk FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND purpose = $3 AND ($4 = '' OR algorithm = $4)
		ORDER BY created_at LIMIT 1`, tenant.ID, keystore.StateActive, keystore.PurposeOIDC, algHint(ctx)).
		Scan(&kid, &alg, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notFoundError{msg: keystore.ErrNoActiveKey.Error()}
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	key, err := s.decryptKey(sealed)
	if err != nil {
		return nil, err
	}
	return signingKey{kid: kid, alg: jose.SignatureAlgorithm(alg), key: key}, nil
}

// SignatureAlgorithms lists the algorithms this tenant can actually sign with
// (one per active key) — never the static allow-list (§7.7).
func (s *Storage) SignatureAlgorithms(ctx context.Context) ([]jose.SignatureAlgorithm, error) {
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT DISTINCT algorithm FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND purpose = $3 ORDER BY algorithm`,
		tenant.ID, keystore.StateActive, keystore.PurposeOIDC)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var algs []jose.SignatureAlgorithm
	for rows.Next() {
		var alg string
		if err := rows.Scan(&alg); err != nil {
			return nil, err
		}
		algs = append(algs, jose.SignatureAlgorithm(alg))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return algs, tx.Commit(ctx)
}

// KeySet publishes the tenant JWKS: active + retiring keys, never retired ones.
func (s *Storage) KeySet(ctx context.Context) ([]op.Key, error) {
	tenant, err := s.tenant(ctx)
	if err != nil {
		return nil, err
	}
	if keys, ok := s.keys.get(tenant.ID); ok {
		return keys, nil
	}
	tx, _, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT kid, algorithm, public_jwk FROM authn.signing_keys
		WHERE tenant_id = $1 AND state IN ($2,$3) AND purpose = $4 ORDER BY created_at`,
		tenant.ID, keystore.StateActive, keystore.StateRetiring, keystore.PurposeOIDC)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []op.Key
	for rows.Next() {
		var kid, alg, publicJWK string
		if err := rows.Scan(&kid, &alg, &publicJWK); err != nil {
			return nil, err
		}
		var jwk jose.JSONWebKey
		if err := json.Unmarshal([]byte(publicJWK), &jwk); err != nil {
			return nil, err
		}
		keys = append(keys, publicKey{kid: kid, alg: jose.SignatureAlgorithm(alg), use: "sig", key: jwk.Key})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	s.keys.put(tenant.ID, keys)
	return keys, nil
}

func (s *Storage) decryptKey(sealed string) (any, error) {
	plaintext, err := keystore.DecryptPrivate(s.cfg.Master, sealed)
	if err != nil {
		return nil, err
	}
	var jwk jose.JSONWebKey
	if err := json.Unmarshal(plaintext, &jwk); err != nil {
		return nil, err
	}
	return jwk.Key, nil
}

// keyCache memoises each tenant's published JWKS for the configured TTL: the
// key set only changes on rotation, but every relying party fetches it.
type keyCache struct {
	mu      sync.Mutex
	entries map[string]keyCacheEntry
	ttl     time.Duration
}

type keyCacheEntry struct {
	keys    []op.Key
	expires time.Time
}

func (c *keyCache) get(tenantID string) ([]op.Key, bool) {
	if c.ttl <= 0 {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[tenantID]
	if !ok || !time.Now().Before(e.expires) {
		return nil, false
	}
	return e.keys, true
}

func (c *keyCache) put(tenantID string, keys []op.Key) {
	if c.ttl <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[tenantID] = keyCacheEntry{keys: keys, expires: time.Now().Add(c.ttl)}
}
