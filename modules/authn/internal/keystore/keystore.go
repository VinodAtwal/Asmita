// Package keystore manages per-tenant signing keys for authn (JWKs): key
// generation, AES-256-GCM sealing of private JWKs at rest, and the
// active→retiring→retired lifecycle. Keys are written by instance jobs on the
// system_batch pool; the request path is SELECT-only and fails closed without
// an active key (D016 §7.7).
package keystore

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

// queries is satisfied by both *pgxpool.Pool and pgx.Tx, so key writes can run
// either directly or inside a caller's transaction (Rotate).
type queries interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

const (
	StateActive   = "active"
	StateNext     = "next"
	StateRetiring = "retiring"
	StateRetired  = "retired"

	defaultAlg = "EdDSA"

	// PurposeOIDC is the tenant's OIDC/JWS signing key — the one the JWKS
	// publishes (D016 §7.7).
	PurposeOIDC = "oidc"
	// PurposeSAML is the tenant's SAML Service Provider key (D031 D13 as
	// amended 2026-10-22). It is a separate key with its own lifecycle: the
	// SP signs XML-DSig, which needs RSA, and must not dictate the algorithm
	// the tenant's OIDC clients see.
	PurposeSAML = "saml"

	// SAMLAlg is the SP key's algorithm: RSA-SHA256 is the XML-DSig signature
	// method the SP uses (D031 D7).
	SAMLAlg = "RS256"
)

var (
	ErrNoActiveKey    = errors.New("authn: no active signing key")
	ErrUnsupportedAlg = errors.New("authn: unsupported signing algorithm")
)

// MasterKey is the AES-256-GCM master key that seals private JWKs at rest.
type MasterKey [32]byte

func canonicalAlg(alg string) (string, error) {
	if alg == "" {
		return defaultAlg, nil
	}
	switch alg {
	case "EdDSA", "RS256", "RS384", "RS512", "ES256", "ES384", "ES512":
		return alg, nil
	default:
		return "", ErrUnsupportedAlg
	}
}

// Generate creates an active OIDC signing key if none exists and returns its
// kid (idempotent: an existing active key is returned unchanged). The SAML SP
// key is a separate row (PurposeSAML) and is never touched here.
func Generate(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant, master MasterKey, alg string) (string, error) {
	if tenant.ID == "" {
		return "", errors.New("authn: key generation requires a tenant")
	}
	var kid string
	err := pool.QueryRow(ctx, `
		SELECT kid FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND purpose = $3 ORDER BY created_at DESC LIMIT 1`,
		tenant.ID, StateActive, PurposeOIDC).Scan(&kid)
	switch {
	case err == nil:
		return kid, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return "", err
	}
	return createKey(ctx, pool, tenant, master, alg, StateActive, nil, PurposeOIDC)
}

// EnsureSAMLKey returns the tenant's active SAML SP key, creating it when the
// tenant has none (idempotent). It is an explicit administrative action —
// never triggered by an unauthenticated request — so the SP's key material is
// never minted on a read path.
func EnsureSAMLKey(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant, master MasterKey) (string, error) {
	if tenant.ID == "" {
		return "", errors.New("authn: sp key generation requires a tenant")
	}
	var kid string
	err := pool.QueryRow(ctx, `
		SELECT kid FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND purpose = $3 ORDER BY created_at DESC LIMIT 1`,
		tenant.ID, StateActive, PurposeSAML).Scan(&kid)
	switch {
	case err == nil:
		return kid, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return "", err
	}
	return createKey(ctx, pool, tenant, master, SAMLAlg, StateActive, nil, PurposeSAML)
}

// RotateSAMLKey retires the tenant's active SAML SP key and creates a new one
// (immediately when force, else after grace). The tenant's OIDC key is not
// touched: the two lifecycles are independent (D031 D13 as amended).
func RotateSAMLKey(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant, master MasterKey, force bool, grace time.Duration) (string, error) {
	if tenant.ID == "" {
		return "", errors.New("authn: sp key rotation requires a tenant")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var curKid string
	err = tx.QueryRow(ctx, `
		SELECT kid FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND purpose = $3 ORDER BY created_at DESC LIMIT 1`,
		tenant.ID, StateActive, PurposeSAML).Scan(&curKid)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return "", err
	default:
		state := StateRetiring
		var retireAfter any = time.Now().UTC().Add(grace)
		if force {
			state = StateRetired
			retireAfter = nil
		}
		if _, err := tx.Exec(ctx, `
			UPDATE authn.signing_keys SET state = $2, retire_after = $3
			WHERE tenant_id = $1 AND kid = $4`, tenant.ID, state, retireAfter, curKid); err != nil {
			return "", err
		}
	}
	kid, err := createKey(ctx, tx, tenant, master, SAMLAlg, StateActive, nil, PurposeSAML)
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND retire_after IS NOT NULL AND retire_after < now()`,
		tenant.ID, StateRetiring); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return kid, nil
}

// Rotate retires the current active OIDC key (immediately when force, else
// after grace), creates a new active key, and drops expired retiring keys
// (§7.7). The retire → create → prune steps run in ONE transaction so a
// failure can never leave the tenant without an active key. The SAML SP key
// is a separate row and is not touched (D031 D13 as amended).
func Rotate(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant, master MasterKey, alg string, force bool, grace time.Duration) (string, error) {
	if tenant.ID == "" {
		return "", errors.New("authn: rotation requires a tenant")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		curKid string
		curAlg string
	)
	err = tx.QueryRow(ctx, `
		SELECT kid, algorithm FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND purpose = $3 ORDER BY created_at DESC LIMIT 1`,
		tenant.ID, StateActive, PurposeOIDC).Scan(&curKid, &curAlg)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		curAlg = ""
	case err != nil:
		return "", err
	default:
		state := StateRetiring
		var retireAfter any = time.Now().UTC().Add(grace)
		if force {
			state = StateRetired
			retireAfter = nil
		}
		if _, err := tx.Exec(ctx, `
			UPDATE authn.signing_keys SET state = $2, retire_after = $3
			WHERE tenant_id = $1 AND kid = $4`, tenant.ID, state, retireAfter, curKid); err != nil {
			return "", err
		}
	}
	if alg == "" {
		alg = curAlg
	}
	kid, err := createKey(ctx, tx, tenant, master, alg, StateActive, nil, PurposeOIDC)
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND retire_after IS NOT NULL AND retire_after < now()`,
		tenant.ID, StateRetiring); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return kid, nil
}

func createKey(ctx context.Context, q queries, tenant tenancy.Tenant, master MasterKey, alg, state string, retireAfter any, purpose string) (string, error) {
	alg, err := canonicalAlg(alg)
	if err != nil {
		return "", err
	}
	if purpose == "" {
		purpose = PurposeOIDC
	}
	priv := newPrivateKey(alg)
	if err := priv.generate(); err != nil {
		return "", err
	}
	id, err := ids.New()
	if err != nil {
		return "", err
	}
	kid := "t" + tenant.ID + "-" + id

	publicJWK, err := jwkJSON(priv.public(), alg, kid)
	if err != nil {
		return "", err
	}
	privateJWK, err := jwkJSON(priv.signer(), alg, kid)
	if err != nil {
		return "", err
	}
	sealed, err := seal(master, privateJWK)
	if err != nil {
		return "", err
	}
	// D031 D13: the SAML SP metadata publishes an X.509 KeyDescriptor, so the
	// SP key carries a self-signed certificate. Only the SP key needs one —
	// it is the only key that signs XML-DSig (RSA only).
	certPEM := ""
	if purpose == PurposeSAML {
		certPEM, err = certificatePEM(priv.signer(), kid)
		if err != nil {
			return "", err
		}
	}
	if _, err := q.Exec(ctx, `
		INSERT INTO authn.signing_keys
			(tenant_id, region, kid, algorithm, private_jwk, public_jwk, state, retire_after, certificate_pem, purpose)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, ''), $10)
		ON CONFLICT (tenant_id, kid) DO NOTHING`,
		tenant.ID, tenant.Region, kid, alg, sealed, string(publicJWK), state, retireAfter, certPEM, purpose); err != nil {
		return "", err
	}
	return kid, nil
}

func jwkJSON(key any, alg, kid string) ([]byte, error) {
	return json.Marshal(jose.JSONWebKey{Key: key, Algorithm: alg, Use: "sig", KeyID: kid})
}

// Open unseals a base64 nonce||ciphertext blob with the master key (fail closed
// on any tampering). This is the generic opener; DecryptPrivate delegates here.
func Open(master MasterKey, sealedB64 string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(sealedB64)
	if err != nil {
		return nil, err
	}
	gcm, err := newGCM(master)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(raw) < ns {
		return nil, errors.New("authn: sealed key too short")
	}
	return gcm.Open(nil, raw[:ns], raw[ns:], nil)
}

// DecryptPrivate unseals a private JWK blob with the master key. A tampered or
// foreign blob is an error (fail closed).
func DecryptPrivate(master MasterKey, sealedB64 string) ([]byte, error) {
	return Open(master, sealedB64)
}

// Seal encrypts plain with the master key as a base64 nonce||ciphertext blob —
// the exported wrapper around seal for non-JWK secrets (032d D7: TOTP secrets).
func Seal(master MasterKey, plain []byte) (string, error) { return seal(master, plain) }

func seal(master MasterKey, plain []byte) (string, error) {
	gcm, err := newGCM(master)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, plain, nil)), nil
}

func newGCM(master MasterKey) (cipher.AEAD, error) {
	block, err := aes.NewCipher(master[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// SupportedAlgs returns the signing allow-list (no HS*; §7.7).
func SupportedAlgs() []string {
	return []string{"EdDSA", "RS256", "RS384", "RS512", "ES256", "ES384", "ES512"}
}
